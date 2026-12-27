#pragma once
#include <algorithm>
#include <cstdint>
#include <string>

// A single 320x240 LVGL screen. The host supplies time, input and storage.
namespace emerald {
enum class Action { None, Pet, Reload, Rename };

struct WindowView {
  // 0..100 = percentage used, -1 = missing ("-"), -2 = awaiting data ("...")
  int used_percent = -1;

  constexpr int remaining_percent() const {
    return used_percent < 0 ? used_percent : 100 - std::min(used_percent, 100);
  }
#ifdef EMERALD_DESKTOP
  int64_t resets_at = 0;
#endif
};

struct ProviderUsage {
  WindowView primary;
  WindowView secondary;
  bool available = false;
};

struct DashboardUsage {
  ProviderUsage codex;
  ProviderUsage claude;
  ProviderUsage antigravity;
  bool live = false;
  bool offline = false;
  bool reloading = false;
};

void mount(const DashboardUsage &initial);
void update_usage(const DashboardUsage &usage);
void set_local_minutes(int minutes_since_midnight);
void show_name(const std::string &name);
void tick(uint32_t ms);
#ifdef EMERALD_DESKTOP
// Desktop input uses scene coordinates. Hover outside the scene to clear it.
Action hover(int x, int y, uint32_t ms);
Action click(int x, int y, uint32_t ms);
#endif
Action tap(int x, int y, uint32_t ms);
} // namespace emerald
