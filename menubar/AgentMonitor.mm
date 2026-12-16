#import "AgentMonitor.h"
#import <Cocoa/Cocoa.h>
#include <fcntl.h>
#include <memory>
#include <poll.h>
#include <sqlite3.h>

// Limit reads to indexed live runs and the IDs observed in the previous
// snapshot. Thread titles stay in AppKit, separate from the companion event
// pipe.
static const char query[] = R"sql(
WITH watched(id) AS (
 SELECT run_id FROM orchestration_v2_projection_runs
 WHERE status IN ('queued','preparing','starting','running','waiting')
 AND status!='queued' AND completed_at IS NULL
 UNION SELECT value FROM json_each(?)
)
SELECT r.run_id, r.provider,
 json_extract(p.payload_json,'$.nativeThreadRef.nativeId'),
 CASE WHEN r.provider='codex' THEN (
  SELECT json_extract(v.payload_json,'$.nativeTurnRef.nativeId')
  FROM orchestration_v2_projection_nodes n
  JOIN orchestration_v2_projection_provider_turns v ON v.provider_turn_id=n.provider_turn_id
  WHERE n.thread_id=r.thread_id AND n.run_id=r.run_id AND n.provider_turn_id IS NOT NULL
  ORDER BY n.rowid DESC LIMIT 1
 ) END,
 CASE WHEN r.completed_at IS NOT NULL THEN
  CASE r.status WHEN 'completed' THEN 'done' WHEN 'failed' THEN 'failed' ELSE 'cancel' END
 WHEN r.status='waiting' OR EXISTS (
  SELECT 1 FROM orchestration_v2_projection_runtime_requests q
  JOIN orchestration_v2_projection_nodes n ON n.node_id=q.node_id
  WHERE q.thread_id=r.thread_id AND n.run_id=r.run_id AND q.status='pending'
  AND q.kind IN ('user_input','command','file-read','file-change','mcp-elicitation','permission')
 ) THEN 'waiting' ELSE 'running' END, t.title
FROM watched w JOIN orchestration_v2_projection_runs r ON r.run_id=w.id
JOIN orchestration_v2_projection_threads t ON t.thread_id=r.thread_id
LEFT JOIN orchestration_v2_projection_provider_threads p ON p.provider_thread_id=r.provider_thread_id
WHERE t.archived_at IS NULL AND t.deleted_at IS NULL
 AND (r.completed_at IS NOT NULL OR r.status IN ('preparing','starting','running','waiting'))
ORDER BY r.rowid DESC
)sql";

@implementation T3Reader {
  NSData *_previous;
}
- (NSArray *)sample:(NSString *)path {
  _threads = @[];
  if (!path) {
    _previous = nil;
    return @[];
  }
  sqlite3 *raw = nullptr;
  int rc = sqlite3_open_v2(path.fileSystemRepresentation, &raw,
                           SQLITE_OPEN_READONLY, nullptr);
  std::unique_ptr<sqlite3, decltype(&sqlite3_close)> db(raw, sqlite3_close);
  if (rc != SQLITE_OK)
    return nil;
  sqlite3_busy_timeout(raw, 25);
  sqlite3_stmt *s = nullptr;
  if (sqlite3_prepare_v2(raw, query, -1, &s, nullptr) != SQLITE_OK)
    return nil;
  std::unique_ptr<sqlite3_stmt, decltype(&sqlite3_finalize)> stmt(
      s, sqlite3_finalize);
  if (_previous)
    sqlite3_bind_text(s, 1, (const char *)_previous.bytes,
                      (int)_previous.length, SQLITE_TRANSIENT);
  NSMutableArray *live = [NSMutableArray array],
                 *events = [NSMutableArray array];
  NSMutableArray *threads = [NSMutableArray array];
  auto field = [s](int i) -> NSString * {
    auto str = (const char *)sqlite3_column_text(s, i);
    return str ? [NSString stringWithUTF8String:str] : @"";
  };
  while ((rc = sqlite3_step(s)) == SQLITE_ROW) {
    NSString *provider = field(1), *state = field(4);
    if ([provider isEqual:@"claudeAgent"])
      provider = @"claude";
    if ([provider isEqual:@"antigravity"])
      provider = @"agy";
    if ([state isEqual:@"running"] || [state isEqual:@"waiting"]) {
      [live addObject:field(0)];
      NSString *title = [[field(5)
          componentsSeparatedByCharactersInSet:NSCharacterSet
                                                   .newlineCharacterSet]
          componentsJoinedByString:@" "];
      title =
          [title stringByTrimmingCharactersInSet:NSCharacterSet
                                                     .whitespaceCharacterSet];
      [threads addObject:@{
        @"title" : title.length ? title : @"Untitled thread",
        @"provider" : provider,
        @"state" : state
      }];
    }
    [events addObject:@{
      @"run" : field(0),
      @"provider" : provider,
      @"session" : field(2),
      @"turn" : field(3),
      @"state" : state
    }];
  }
  if (rc != SQLITE_DONE)
    return nil;
  _threads = threads;
  _previous = [NSJSONSerialization dataWithJSONObject:live options:0 error:nil];
  return events;
}
@end

@implementation AgentMonitor {
  dispatch_source_t _timer;
  NSTask *_worker;
}
- (void)start:(void (^)(NSDictionary *))receive {
  NSString *dir =
      NSBundle.mainBundle.executablePath.stringByDeletingLastPathComponent;
  NSString *base = NSProcessInfo.processInfo.environment[@"T3CODE_HOME"];
  if (!base.length)
    base = [NSHomeDirectory() stringByAppendingPathComponent:@".t3"];
  NSString *db =
      [base stringByAppendingPathComponent:@"userdata/statev2.sqlite"];
  NSPipe *input = [NSPipe pipe], *output = [NSPipe pipe];
  _worker = [NSTask new];
  _worker.executableURL =
      [NSURL fileURLWithPath:[dir stringByAppendingPathComponent:@"emerald"]];
  _worker.arguments = @[ @"activity" ];
  _worker.standardInput = input;
  _worker.standardOutput = output;
  _worker.standardError = NSFileHandle.fileHandleWithNullDevice;
  if (![_worker launchAndReturnError:nil])
    return;
  fcntl(input.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1);
  T3Reader *reader = [T3Reader new];
  auto queue = dispatch_queue_create("emerald.agents", DISPATCH_QUEUE_SERIAL);
  _timer = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, queue);
  dispatch_source_set_timer(_timer, DISPATCH_TIME_NOW, NSEC_PER_SEC,
                            NSEC_PER_MSEC * 80);
  __weak typeof(self) weak = self;
  dispatch_source_set_event_handler(_timer, ^{
    @autoreleasepool {
      BOOL enabled = ![NSUserDefaults.standardUserDefaults
          boolForKey:@"disableT3Activity"];
      BOOL open =
          enabled &&
          [NSRunningApplication
              runningApplicationsWithBundleIdentifier:@"com.t3tools.t3code"]
              .count;
      NSArray *events = [reader sample:open ? db : nil];
      NSMutableData *data =
          [[NSJSONSerialization dataWithJSONObject:events ?: @[]
                                           options:0
                                             error:nil] mutableCopy];
      [data appendBytes:"\n" length:1];
      NSFileHandle *writer = input.fileHandleForWriting,
                   *response = output.fileHandleForReading;
      if (![writer writeData:data error:nil])
        return;
      struct pollfd fd = {response.fileDescriptor, POLLIN, 0};
      if (poll(&fd, 1, 1500) <= 0)
        return;
      NSData *bytes = response.availableData;
      if (!bytes.length)
        return;
      NSMutableDictionary *summary =
          [NSJSONSerialization JSONObjectWithData:bytes
                                          options:NSJSONReadingMutableContainers
                                            error:nil];
      summary[@"threads"] = reader.threads;
      summary[@"t3"] = @(open && events != nil);
      dispatch_async(dispatch_get_main_queue(), ^{
        if (weak && summary)
          receive(summary);
      });
    }
  });
  dispatch_resume(_timer);
}
- (void)stop {
  if (_timer)
    dispatch_source_cancel(_timer);
  _timer = nil;
  if (_worker.running)
    [_worker terminate];
  _worker = nil;
}
@end
