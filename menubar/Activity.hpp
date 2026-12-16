#pragma once
#include <map>
#include <string>

namespace emerald {
enum class Pulse { None, Completed, Failed };
struct Activity {
  bool available = false;
  int running = 0, waiting = 0;
  std::map<std::string, int> providers;
  Pulse pulse = Pulse::None;
};
} // namespace emerald
