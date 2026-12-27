#pragma once
#include <algorithm>
#include <cmath>
#include <string>
#include <vector>

namespace emerald {

struct DisplayRect {
  double x = 0;
  double y = 0;
  double width = 0;
  double height = 0;
};

struct DisplayInfo {
  std::string id;   // Persistent hardware UUID (or fallback display ID)
  std::string name; // Localized display name
  DisplayRect frame;
  DisplayRect visible_frame;
  DisplayRect aux_left;
  DisplayRect aux_right;
  double safe_top = 0;

  bool has_physical_notch() const {
    return safe_top > 0 && aux_left.width > 0 && aux_left.height > 0 &&
           aux_right.width > 0 && aux_right.height > 0;
  }
};

enum class DisplayMode { Auto, MenuBarOnly, Specific };

struct DisplayPreference {
  DisplayMode mode = DisplayMode::Auto;
  std::string target_id;
  std::string target_name;
};

constexpr double kExternalNotchWidth = 188.0;
constexpr double kExternalNotchMinHeight = 32.0;

inline DisplayPreference
parse_display_preference(const std::string &mode_raw,
                         const std::string &target_id,
                         const std::string &target_name) {
  if (mode_raw == "menubar")
    return {DisplayMode::MenuBarOnly, {}, {}};
  if (mode_raw == "specific" && (!target_id.empty() || !target_name.empty()))
    return {DisplayMode::Specific, target_id, target_name};
  return {DisplayMode::Auto, {}, {}};
}

inline std::string serialize_display_mode(DisplayMode mode) {
  switch (mode) {
  case DisplayMode::MenuBarOnly:
    return "menubar";
  case DisplayMode::Specific:
    return "specific";
  case DisplayMode::Auto:
  default:
    return "auto";
  }
}

// Returns the index into `displays` where the notch should appear, or -1 to
// fall back to the menu bar icon.
inline int select_notch_display(const std::vector<DisplayInfo> &displays,
                                const DisplayPreference &pref,
                                bool force_menu_bar = false) {
  if (force_menu_bar || pref.mode == DisplayMode::MenuBarOnly)
    return -1;

  if (pref.mode == DisplayMode::Specific) {
    if (!pref.target_id.empty()) {
      for (int i = 0; i < static_cast<int>(displays.size()); ++i) {
        if (displays[i].id == pref.target_id)
          return i;
      }
    }
    if (!pref.target_name.empty()) {
      for (int i = 0; i < static_cast<int>(displays.size()); ++i) {
        if (displays[i].name == pref.target_name)
          return i;
      }
    }
    // Chosen display is disconnected: stay out of other displays (e.g. built-in
    // MacBook notch) and fall back to the menu bar icon until it reconnects.
    return -1;
  }

  // Auto: first display with a physical notch.
  for (int i = 0; i < static_cast<int>(displays.size()); ++i) {
    if (displays[i].has_physical_notch())
      return i;
  }
  return -1;
}

// Computes the compact notch rectangle in AppKit screen coordinates
// (bottom-left origin) for either a physical-notch display or an
// external/non-notch display.
inline DisplayRect compute_compact_notch_rect(const DisplayInfo &d) {
  const double top = d.frame.y + d.frame.height;
  if (d.has_physical_notch()) {
    const double left = d.aux_left.x + d.aux_left.width;
    const double right = d.aux_right.x;
    const double h = d.safe_top;
    return {left - 38.0, top - h, (right - left) + 76.0, h};
  }
  const double visible_top = d.visible_frame.y + d.visible_frame.height;
  const double menu_bar = std::max(0.0, top - visible_top);
  const double h = std::max(kExternalNotchMinHeight, menu_bar);
  const double w =
      std::min(kExternalNotchWidth, std::max(120.0, d.frame.width - 40.0));
  const double x = std::floor(d.frame.x + (d.frame.width - w) / 2.0);
  return {x, top - h, w, h};
}

} // namespace emerald
