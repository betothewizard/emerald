#import "Integrations.h"
#include <sys/stat.h>

@implementation CLIIntegration {
  NSString *_tool;
  NSString *_folder;
}

+ (NSArray<CLIIntegration *> *)providersAtHome:(NSString *)home
                                   environment:(NSDictionary *)env {
  NSMutableArray *result = [NSMutableArray array];
  NSMutableArray *dirs = [NSMutableArray
      arrayWithArray:[env[@"PATH"] componentsSeparatedByString:@":"]];
  [dirs addObjectsFromArray:@[ @"/opt/homebrew/bin", @"/usr/local/bin" ]];
  for (NSString *dir in @[
         @".local/bin", @".vite-plus/bin", @".npm-global/bin", @".bun/bin",
         @".volta/bin", @".cargo/bin"
       ])
    [dirs addObject:[home stringByAppendingPathComponent:dir]];

  for (NSArray *spec in @[
         @[ @"codex", @"Codex CLI", @"CODEX_HOME", @".codex", @"hooks.json" ],
         @[
           @"claude", @"Claude Code", @"CLAUDE_CONFIG_DIR", @".claude",
           @"settings.json"
         ],
         @[ @"agy", @"Antigravity CLI", @"", @".gemini/config", @"hooks.json" ]
       ]) {
    CLIIntegration *item = [CLIIntegration new];
    item->_tool = spec[0];
    item->_name = spec[1];
    NSString *base = env[spec[2]];
    if (!base.isAbsolutePath)
      base = [home stringByAppendingPathComponent:spec[3]];
    item->_config = [base stringByAppendingPathComponent:spec[4]];
    item->_folder = [home stringByAppendingPathComponent:
                              @"Library/Application Support/emerald/hooks"];
    for (NSString *dir in dirs) {
      if (dir.isAbsolutePath &&
          [NSFileManager.defaultManager
              isExecutableFileAtPath:
                  [dir stringByAppendingPathComponent:item->_tool]]) {
        item->_detected = YES;
        break;
      }
    }
    [result addObject:item];
  }
  return result;
}

- (NSString *)key {
  return [_tool isEqual:@"agy"] ? @"emerald-chime" : @"hooks";
}

- (NSArray *)events {
  if ([_tool isEqual:@"agy"])
    return @[ @"Stop", @"PreInvocation" ];
  if ([_tool isEqual:@"claude"])
    return @[ @"Stop", @"UserPromptSubmit", @"Interrupt", @"StopFailure" ];
  return @[ @"Stop", @"UserPromptSubmit", @"Interrupt" ];
}
- (NSDictionary *)entry {
  NSString *path = [[_folder stringByAppendingPathComponent:@"chime"]
      stringByReplacingOccurrencesOfString:@"'"
                                withString:@"'\\''"];
  NSDictionary *command = @{
    @"type" : @"command",
    @"command" : [NSString stringWithFormat:@"'%@' %@", path, _tool]
  };
  return [_tool isEqual:@"agy"] ? command : @{@"hooks" : @[ command ]};
}

- (NSMutableDictionary *)readConfig:(NSData *)data {
  if (!data)
    return [NSMutableDictionary dictionary];
  id root =
      [NSJSONSerialization JSONObjectWithData:data
                                      options:NSJSONReadingMutableContainers
                                        error:nil];
  if (![root isKindOfClass:NSMutableDictionary.class])
    return nil;
  id group = root[self.key];
  if (group && ![group isKindOfClass:NSMutableDictionary.class])
    return nil;
  for (NSString *event in self.events) {
    id list = group[event];
    if (list && ![list isKindOfClass:NSMutableArray.class])
      return nil;
  }
  return root;
}

- (BOOL)installed {
  NSDictionary *root =
      [self readConfig:[NSData dataWithContentsOfFile:_config]];
  return [root[self.key][@"Stop"] containsObject:self.entry];
}

- (BOOL)tracksActivity {
  NSDictionary *root =
      [self readConfig:[NSData dataWithContentsOfFile:_config]];
  return [root[self.key][self.events[1]] containsObject:self.entry];
}

// Stage in the same directory so readers never see a partial file.
static BOOL replaceFile(NSString *path, NSData *bytes, mode_t mode,
                        NSData *original) {
  NSFileManager *fm = NSFileManager.defaultManager;
  NSString *dir = path.stringByDeletingLastPathComponent;
  if (!bytes || ![fm createDirectoryAtPath:dir
                    withIntermediateDirectories:YES
                                     attributes:@{
                                       NSFilePosixPermissions : @0700
                                     }
                                          error:nil])
    return NO;
  NSString *temp = [dir stringByAppendingPathComponent:NSUUID.UUID.UUIDString];
  if (![fm createFileAtPath:temp
                   contents:bytes
                 attributes:@{
                   NSFilePosixPermissions : @(mode)
                 }])
    return NO;
  BOOL ok = original
                ? [[NSData dataWithContentsOfFile:path] isEqual:original] &&
                      rename(temp.fileSystemRepresentation,
                             path.fileSystemRepresentation) == 0
                : renamex_np(temp.fileSystemRepresentation,
                             path.fileSystemRepresentation, RENAME_EXCL) == 0;
  if (!ok)
    [fm removeItemAtPath:temp error:nil];
  return ok;
}

- (NSString *)installSoundHelper:(NSString *)resources {
  for (NSString *file in @[ @"done.wav", @"chime" ]) {
    NSString *dest = [_folder stringByAppendingPathComponent:file];
    NSData *old = [NSData dataWithContentsOfFile:dest];
    NSData *data = [NSData
        dataWithContentsOfFile:[resources stringByAppendingPathComponent:file]];
    if (![data isEqual:old] &&
        !replaceFile(dest, data, [file isEqual:@"chime"] ? 0700 : 0600, old))
      return @"Could not install the sound helper. Rebuild the app and try "
             @"again.";
  }
  return nil;
}

- (NSString *)setEnabled:(BOOL)enabled resources:(NSString *)resources {
  struct stat st;
  BOOL exists = lstat(_config.fileSystemRepresentation, &st) == 0;
  if ((exists &&
       (!S_ISREG(st.st_mode) || st.st_uid != getuid() || st.st_nlink != 1)) ||
      (!exists && errno != ENOENT))
    return @"Cannot safely edit this file. Check its permissions and links.";
  NSData *before = [NSData dataWithContentsOfFile:_config];
  NSMutableDictionary *root = [self readConfig:before];
  if (!root || (exists && !before))
    return @"Check the JSON and Stop hook format. No changes were made.";
  NSMutableDictionary *group =
      root[self.key] ?: [NSMutableDictionary dictionary];
  NSMutableArray *stops = group[@"Stop"] ?: [NSMutableArray array];
  NSDictionary *entry = self.entry;
  if (enabled) {
    if ([_tool isEqual:@"agy"] && root[self.key] &&
        ![stops containsObject:entry])
      return @"A different hook already uses the name emerald-chime.";
    if (NSString *error = [self installSoundHelper:resources])
      return error;
  }
  BOOL changed = NO;
  for (NSString *event in self.events) {
    NSMutableArray *list = group[event] ?: [NSMutableArray array];
    if ([list containsObject:entry] == enabled)
      continue;
    changed = YES;
    if (enabled)
      [list addObject:entry];
    else
      [list removeObject:entry];
    if (list.count)
      group[event] = list;
    else
      [group removeObjectForKey:event];
  }
  if (!changed)
    return nil;
  if (group.count)
    root[self.key] = group;
  else
    [root removeObjectForKey:self.key];
  NSData *bytes = [NSJSONSerialization
      dataWithJSONObject:root
                 options:NSJSONWritingPrettyPrinted |
                         NSJSONWritingWithoutEscapingSlashes
                   error:nil];
  if (!replaceFile(_config, bytes, exists ? st.st_mode & 0777 : 0600, before))
    return @"Could not save changes. Check permissions or retry if the file "
           @"changed.";
  return nil;
}
@end
