#import "NotchSpace.h"
#include <dlfcn.h>

namespace {
using Connection = uint32_t;
using Space = uint64_t;
using WindowList = void (*)(Connection, CFArrayRef, CFArrayRef);
using SpaceList = void (*)(Connection, CFArrayRef);

// These WindowServer functions are private. Keep the regular AppKit panels
// operational when a system lacks any part of the overlay lifecycle.
template <typename T> T lookup(const char *name) {
  return reinterpret_cast<T>(dlsym(RTLD_DEFAULT, name));
}
struct SpaceAPI {
  Connection (*connection)() =
      lookup<decltype(connection)>("_CGSDefaultConnection");
  Space (*create)(Connection, int,
                  CFDictionaryRef) = lookup<decltype(create)>("CGSSpaceCreate");
  void (*level)(Connection, Space,
                int) = lookup<decltype(level)>("CGSSpaceSetAbsoluteLevel");
  SpaceList show = lookup<SpaceList>("CGSShowSpaces");
  SpaceList hide = lookup<SpaceList>("CGSHideSpaces");
  WindowList add = lookup<WindowList>("CGSAddWindowsToSpaces");
  WindowList remove = lookup<WindowList>("CGSRemoveWindowsFromSpaces");
  void (*destroy)(Connection,
                  Space) = lookup<decltype(destroy)>("CGSSpaceDestroy");
  CFArrayRef (*members)(Connection, Connection, CFArrayRef, uint32_t,
                        uint64_t *, uint64_t *) =
      lookup<decltype(members)>("CGSCopyWindowsWithOptionsAndTags");

  bool available() const {
    return connection && create && level && show && hide && add && remove &&
           destroy && members;
  }
};
const SpaceAPI api;
} // namespace

@implementation NotchSpace {
  Connection _connection;
  Space _space;
  NSArray *_ids;
  NSArray *_windows;
}
- (instancetype)initWithPanel:(NSPanel *)panel shadow:(NSPanel *)shadow {
  self = [super init];
  if (!self || !api.available() || panel.windowNumber <= 0 ||
      shadow.windowNumber <= 0)
    return nil;
  _connection = api.connection();
  if (!_connection)
    return nil;
  _space = api.create(_connection, 1, nullptr);
  if (!_space)
    return nil;
  _ids = @[ @(_space) ];
  _windows = @[ @(panel.windowNumber), @(shadow.windowNumber) ];
  api.level(_connection, _space, INT32_MAX);
  api.show(_connection, (__bridge CFArrayRef)_ids);
  api.add(_connection, (__bridge CFArrayRef)_windows,
          (__bridge CFArrayRef)_ids);
  if (![self containsBothPanels])
    return nil;
  return self;
}
- (BOOL)containsBothPanels {
  // Query our own Space directly. Window-to-Space lookups can omit overlays.
  uint64_t required = 0, excluded = 0;
  constexpr uint32_t includeHidden = 7;
  NSArray *members = CFBridgingRelease(
      api.members(_connection, _connection, (__bridge CFArrayRef)_ids,
                  includeHidden, &required, &excluded));
  return [members containsObject:_windows[0]] &&
         [members containsObject:_windows[1]];
}
- (void)dealloc {
  if (!_space)
    return;
  api.remove(_connection, (__bridge CFArrayRef)_windows,
             (__bridge CFArrayRef)_ids);
  api.hide(_connection, (__bridge CFArrayRef)_ids);
  api.destroy(_connection, _space);
}
@end
