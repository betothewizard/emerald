#import "Integrations.h"
#include <cstdio>
#include <sys/stat.h>

#define CHECK(x)                                                               \
  do {                                                                         \
    if (!(x)) {                                                                \
      fprintf(stderr, "Integration test failed at line %d\n", __LINE__);       \
      return 1;                                                                \
    }                                                                          \
  } while (0)

int main(int argc, char **argv) {
  @autoreleasepool {
    CHECK(argc == 2);
    NSString *resources = [NSString stringWithUTF8String:argv[1]];
    NSFileManager *fm = NSFileManager.defaultManager;
    NSString *home = [NSTemporaryDirectory()
        stringByAppendingPathComponent:
            [@"emerald's test "
                stringByAppendingString:NSUUID.UUID.UUIDString]];
    NSString *bin = [home stringByAppendingPathComponent:@".local/bin"];
    CHECK([fm createDirectoryAtPath:bin
        withIntermediateDirectories:YES
                         attributes:nil
                              error:nil]);
    for (NSString *tool in @[ @"codex", @"claude", @"agy" ]) {
      CHECK([fm createFileAtPath:[bin stringByAppendingPathComponent:tool]
                        contents:NSData.data
                      attributes:@{
                        NSFilePosixPermissions : @0700
                      }]);
    }
    NSArray<CLIIntegration *> *items =
        [CLIIntegration providersAtHome:home environment:@{@"PATH" : @"/bin"}];
    CHECK(items.count == 3);
    for (CLIIntegration *item in items) {
      CHECK(item.detected && !item.installed);
      CHECK(![item setEnabled:YES resources:resources]);
      CHECK(item.installed && item.tracksActivity);
      CHECK([fm
          isExecutableFileAtPath:
              [home stringByAppendingPathComponent:
                        @"Library/Application Support/emerald/hooks/chime"]]);
      struct stat st;
      CHECK(stat(item.config.fileSystemRepresentation, &st) == 0 &&
            (st.st_mode & 0777) == 0600);
      CHECK(![item setEnabled:NO resources:resources]);
      CHECK(!item.installed && !item.tracksActivity);
      NSDictionary *other = @{@"type" : @"command", @"command" : @"echo hello"};
      NSDictionary *existing =
          item == items.lastObject
              ? @{@"other" : @{@"Stop" : @[ other ]}}
              : @{
                  @"hooks" : @{@"Stop" : @[
                    @{@"hooks" : @[ other ]}
                  ]},
                  @"theme" : @"dark"
                };
      NSData *data = [NSJSONSerialization dataWithJSONObject:existing
                                                     options:0
                                                       error:nil];
      CHECK([data writeToFile:item.config atomically:YES]);
      CHECK(![item setEnabled:YES resources:resources]);
      NSData *once = [NSData dataWithContentsOfFile:item.config];
      CHECK(![item setEnabled:YES resources:resources]);
      CHECK([once isEqual:[NSData dataWithContentsOfFile:item.config]]);
      CHECK(![item setEnabled:NO resources:resources]);
      CHECK([existing
          isEqual:[NSJSONSerialization
                      JSONObjectWithData:[NSData
                                             dataWithContentsOfFile:item.config]
                                 options:0
                                   error:nil]]);
      for (NSString *invalid in @[
             @"{", @"[]",
             item == items.lastObject ? @"{\"emerald-chime\":{}}"
                                      : @"{\"hooks\":{\"Stop\":1}}"
           ]) {
        NSData *bad = [invalid dataUsingEncoding:NSUTF8StringEncoding];
        CHECK([bad writeToFile:item.config atomically:YES]);
        CHECK([item setEnabled:YES resources:resources]);
        CHECK([bad isEqual:[NSData dataWithContentsOfFile:item.config]]);
      }
      CHECK([fm removeItemAtPath:item.config error:nil]);
      CHECK([fm createSymbolicLinkAtPath:item.config
                     withDestinationPath:@"missing"
                                   error:nil]);
      CHECK([item setEnabled:YES resources:resources]);
    }
    CHECK([fm removeItemAtPath:home error:nil]);
  }
}
