#import "AgentMonitor.h"
#include <cstdio>
#include <sqlite3.h>
#define CHECK(x)                                                               \
  do {                                                                         \
    if (!(x)) {                                                                \
      fprintf(stderr, "Monitor check failed at %d\n", __LINE__);               \
      return 1;                                                                \
    }                                                                          \
  } while (0)
int main() {
  @autoreleasepool {
    NSString *path = [NSTemporaryDirectory()
        stringByAppendingPathComponent:NSUUID.UUID.UUIDString];
    T3Reader *reader = [T3Reader new];
    CHECK([reader sample:path] == nil &&
          ![NSFileManager.defaultManager fileExistsAtPath:path]);
    sqlite3 *db = nullptr;
    CHECK(sqlite3_open(path.fileSystemRepresentation, &db) == SQLITE_OK);
    auto sql = [db](const char *statement) {
      return sqlite3_exec(db, statement, nullptr, nullptr, nullptr) ==
             SQLITE_OK;
    };
    CHECK(sql(R"sql(
 PRAGMA journal_mode=WAL;
 CREATE TABLE orchestration_v2_projection_threads(thread_id,archived_at,deleted_at,title);
 CREATE TABLE orchestration_v2_projection_runs(run_id,thread_id,provider,status,completed_at,provider_thread_id);
 CREATE TABLE orchestration_v2_projection_nodes(node_id,run_id,thread_id,provider_turn_id);
 CREATE TABLE orchestration_v2_projection_runtime_requests(thread_id,node_id,status,kind);
 CREATE TABLE orchestration_v2_projection_provider_threads(provider_thread_id,payload_json);
 CREATE TABLE orchestration_v2_projection_provider_turns(provider_turn_id,payload_json);
 INSERT INTO orchestration_v2_projection_threads VALUES(1,NULL,NULL,'Build emerald'),(2,1,NULL,'Archived');
 INSERT INTO orchestration_v2_projection_runs VALUES
 ('a',1,'codex','running',NULL,'p'),('b',2,'claudeAgent','running',NULL,'p'),
 ('c',1,'codex','queued',NULL,'p'),('old',1,'codex','completed',1,'p');
 INSERT INTO orchestration_v2_projection_nodes VALUES('prev','old',1,NULL),('ask','a',1,'t');
 INSERT INTO orchestration_v2_projection_runtime_requests VALUES(1,'prev','pending','command');
 INSERT INTO orchestration_v2_projection_provider_threads VALUES('p','{"nativeThreadRef":{"nativeId":"session"}}');
 INSERT INTO orchestration_v2_projection_provider_turns VALUES('t','{"nativeTurnRef":{"nativeId":"turn"}}');
 )sql"));
    NSArray *rows = [reader sample:path];
    CHECK(reader.threads.count == 1 &&
          [reader.threads.firstObject[@"title"] isEqual:@"Build emerald"] &&
          !rows[0][@"title"]);
    CHECK(
        sql("UPDATE orchestration_v2_projection_threads SET title='Đổi tên'"));
    CHECK([reader sample:path].count == 1 &&
          [reader.threads.firstObject[@"title"] isEqual:@"Đổi tên"]);
    CHECK(rows.count == 1 && [rows[0][@"session"] isEqual:@"session"] &&
          [rows[0][@"turn"] isEqual:@"turn"] &&
          [rows[0][@"state"] isEqual:@"running"]);
    CHECK(sql("INSERT INTO orchestration_v2_projection_runtime_requests "
              "VALUES(1,'ask','pending','user_input')"));
    CHECK([[reader sample:path][0][@"state"] isEqual:@"waiting"]);
    CHECK(sql("UPDATE orchestration_v2_projection_runs SET "
              "status='completed',completed_at=2 WHERE run_id='a'"));
    CHECK([[reader sample:path][0][@"state"] isEqual:@"done"]);
    CHECK([reader sample:path].count == 0 && reader.threads.count == 0);
    CHECK(sql("UPDATE orchestration_v2_projection_runs SET "
              "status='running',completed_at=NULL WHERE run_id='a'"));
    CHECK([reader sample:path].count == 1);
    CHECK([reader sample:nil].count == 0);
    CHECK(sql("UPDATE orchestration_v2_projection_runs SET "
              "status='completed',completed_at=2 WHERE run_id='a'"));
    CHECK([reader sample:path].count == 0 && reader.threads.count == 0);
    sqlite3_close(db);
    [NSFileManager.defaultManager removeItemAtPath:path error:nil];
  }
}
