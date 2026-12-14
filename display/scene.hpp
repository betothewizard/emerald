#pragma once
#include <cstdint>
#include <string>

// A single 320x240 LVGL screen. The host supplies time, input and storage.
namespace emerald {
struct DemoUsage {
  int codex_5h, codex_7d;
  int claude_5h, claude_7d;
  int antigravity_pro, antigravity_flash;
};
void mount(DemoUsage sample);
void show_name(const std::string &name);
void tick(uint32_t ms);
void tap(int x, int y, uint32_t ms);
} // namespace emerald
