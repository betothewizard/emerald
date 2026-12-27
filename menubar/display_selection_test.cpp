#include "DisplaySelection.hpp"
#include <cmath>
#include <vector>

namespace {
using namespace emerald;

DisplayInfo make_macbook() {
  DisplayInfo d;
  d.id = "UUID-MACBOOK";
  d.name = "Built-in Retina Display";
  d.frame = {0, 0, 1512, 982};
  d.visible_frame = {0, 0, 1512, 950};
  d.aux_left = {0, 950, 666, 32};
  d.aux_right = {846, 950, 666, 32};
  d.safe_top = 32;
  return d;
}

DisplayInfo make_external(const std::string &id = "UUID-EXTERNAL",
                          const std::string &name = "DELL U2723QE",
                          double x = 1512, double y = 0) {
  DisplayInfo d;
  d.id = id;
  d.name = name;
  d.frame = {x, y, 2560, 1440};
  d.visible_frame = {x, y, 2560, 1416}; // 24pt macOS menu bar
  d.safe_top = 0;
  return d;
}

bool near(double a, double b) { return std::abs(a - b) < 0.001; }
} // namespace

int main() {
  const auto mac = make_macbook();
  const auto ext = make_external();
  const std::vector<DisplayInfo> both = {mac, ext};

  // Auto picks the physical notch display.
  auto auto_pref = parse_display_preference("auto", "", "");
  if (select_notch_display(both, auto_pref) != 0)
    return 1;
  if (select_notch_display({ext}, auto_pref) != -1)
    return 2;

  // Specific external display moves notch off the MacBook onto the external.
  auto ext_pref =
      parse_display_preference("specific", "UUID-EXTERNAL", "DELL U2723QE");
  if (select_notch_display(both, ext_pref) != 1)
    return 3;

  // When chosen external display is unplugged, fall back to menu bar (-1)
  // rather than showing on the MacBook built-in screen.
  if (select_notch_display({mac}, ext_pref) != -1)
    return 4;

  // Name fallback works if display UUID changed but monitor name matches.
  auto ext_new_id = make_external("UUID-OTHER", "DELL U2723QE");
  if (select_notch_display({mac, ext_new_id}, ext_pref) != 1)
    return 5;

  // MenuBarOnly hides the notch everywhere.
  auto bar_pref = parse_display_preference("menubar", "", "");
  if (select_notch_display(both, bar_pref) != -1)
    return 6;

  // --menu-bar CLI override always wins.
  if (select_notch_display(both, ext_pref, true) != -1)
    return 7;

  // Physical notch geometry preserves exact auxiliary-area margins.
  auto mac_rect = compute_compact_notch_rect(mac);
  if (!near(mac_rect.x, 666 - 38) || !near(mac_rect.y, 982 - 32) ||
      !near(mac_rect.width, (846 - 666) + 76) || !near(mac_rect.height, 32))
    return 8;

  // External non-notch display centers a 188x32 pill at the top edge.
  auto ext_rect = compute_compact_notch_rect(ext);
  if (!near(ext_rect.x, 1512 + (2560 - 188) / 2.0) ||
      !near(ext_rect.y, 1440 - 32) || !near(ext_rect.width, 188) ||
      !near(ext_rect.height, 32))
    return 9;

  // Taller menu bar on external display expands notch height to match.
  auto tall = make_external();
  tall.visible_frame.height = 1402; // 38pt menu bar
  auto tall_rect = compute_compact_notch_rect(tall);
  if (!near(tall_rect.height, 38) || !near(tall_rect.y, 1440 - 38))
    return 10;

  return 0;
}
