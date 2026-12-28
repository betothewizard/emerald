#include "scene.hpp"
#include "defaults.hpp"
#include "pet_sprite.hpp"
#include <algorithm>
#include <cmath>
#include <ctime>
#include <lvgl.h>

#ifdef ESP_PLATFORM
#include <esp_attr.h>
#define EMERALD_CANVAS_RAM EXT_RAM_BSS_ATTR
#else
#define EMERALD_CANVAS_RAM
#endif

namespace emerald {
namespace {
alignas(4) EMERALD_CANVAS_RAM uint16_t pixels[height][width];
lv_obj_t *canvas, *title, *badge;
uint32_t tapped = 0;
uint32_t reload_pressed_at = 0;
bool happy = false;
bool reload_flash = false;
bool mounted = false;
int sky_minutes = 18 * 60 + 15; // Sunset default when host has no clock.
unsigned last_frame = 0;
bool reloading = false;
#ifdef EMERALD_DESKTOP
DashboardUsage current_usage;
Action hovered = Action::None;
int hovered_meter = -1;
int gaze = 0;
uint32_t entered_at = 0;
lv_obj_t *hint = nullptr;
#else
constexpr Action hovered = Action::None;
#endif

struct MeterSlot {
  int bar_x = 0;
  int bar_y = 0;
  unsigned color = 0;
  lv_obj_t *value = nullptr;
};

MeterSlot meters[6];

void box(int x, int y, int w, int h, unsigned rgb) {
  auto color = lv_color_to_u16(lv_color_hex(rgb));
  if (w <= 0 || h <= 0)
    return;
  for (int j = std::max(y, 0); j < std::min(height, y + h); ++j)
    std::fill(pixels[j] + std::clamp(x, 0, width),
              pixels[j] + std::clamp(x + w, 0, width), color);
}

constexpr int dashboard_y = 174;

// Render the soft sunset once, then restore just the animated areas.
constexpr int left = 92, top = 36, patch_width = 152, patch_height = 134;
EMERALD_CANVAS_RAM uint16_t backdrop[patch_height][patch_width];

constexpr int btn_x = 288, btn_y = 6, btn_w = 24, btn_h = 20;
uint16_t btn_backdrop[btn_h][btn_w];

unsigned mix(unsigned a, unsigned b, float t) {
  t = std::clamp(t, 0.f, 1.f);
  unsigned c = 0;
  for (int shift : {0, 8, 16}) {
    unsigned start = (a >> shift) & 255, end = (b >> shift) & 255;
    c |= static_cast<unsigned>(start + (float(end) - start) * t) << shift;
  }
  return c;
}

struct SkyPalette {
  unsigned sky_top;
  unsigned sky_horizon;
  unsigned glow_color;
  unsigned orb_color;
  unsigned far_hill;
  unsigned near_hill;
  unsigned ground;
  unsigned vignette;
  float orb_x;
  float orb_y;
  float glow_strength;
  float orb_strength;
  float star_alpha;
  float cloud_alpha;
  float moon_crescent;
};

constexpr SkyPalette kNight = {
    0x0d1028, 0x222952, 0x566da8, 0xd8e5ff, 0x1b2040,
    0x131730, 0x0c1024, 0x090b1d, 246.f,    76.f,
    0.48f,    0.85f,    1.00f,    0.00f,    1.00f,
};

constexpr SkyPalette kDawn = {
    0x2c386b, 0xdd8d8f, 0xffb388, 0xffe6b0, 0x524976,
    0x37365b, 0x202340, 0x241f42, 244.f,    90.f,
    0.78f,    0.75f,    0.25f,    0.00f,    0.00f,
};

constexpr SkyPalette kDay = {
    0x2f588a, 0x86aec8, 0xd9eaec, 0xfff3c8, 0x517196,
    0x395375, 0x233652, 0x26466d, 248.f,    60.f,
    0.58f,    0.78f,    0.00f,    0.80f,    0.00f,
};

constexpr SkyPalette kSunset = {
    0x211e40, 0xa86f93, 0xffad80, 0xffdfa4, 0x49416c,
    0x323254, 0x1b203d, 0x211b3a, 247.f,    83.f,
    0.78f,    0.70f,    0.85f,    0.00f,    0.00f,
};

float lerpf(float a, float b, float t) { return a + (b - a) * t; }

SkyPalette blend_palette(const SkyPalette &a, const SkyPalette &b, float t) {
  t = std::clamp(t, 0.f, 1.f);
  float s = t * t * (3.f - 2.f * t);
  return {
      mix(a.sky_top, b.sky_top, s),
      mix(a.sky_horizon, b.sky_horizon, s),
      mix(a.glow_color, b.glow_color, s),
      mix(a.orb_color, b.orb_color, s),
      mix(a.far_hill, b.far_hill, s),
      mix(a.near_hill, b.near_hill, s),
      mix(a.ground, b.ground, s),
      mix(a.vignette, b.vignette, s),
      lerpf(a.orb_x, b.orb_x, s),
      lerpf(a.orb_y, b.orb_y, s),
      lerpf(a.glow_strength, b.glow_strength, s),
      lerpf(a.orb_strength, b.orb_strength, s),
      lerpf(a.star_alpha, b.star_alpha, s),
      lerpf(a.cloud_alpha, b.cloud_alpha, s),
      lerpf(a.moon_crescent, b.moon_crescent, s),
  };
}

SkyPalette palette_for_minutes(int minutes) {
  int m = ((minutes % 1440) + 1440) % 1440;
  struct Keyframe {
    int minute;
    const SkyPalette *palette;
  };
  constexpr Keyframe frames[] = {
      {0, &kNight}, {270, &kNight},   {375, &kDawn},   {570, &kDay},
      {960, &kDay}, {1095, &kSunset}, {1290, &kNight}, {1440, &kNight},
  };
  for (size_t i = 0; i + 1 < sizeof(frames) / sizeof(frames[0]); ++i) {
    if (m <= frames[i + 1].minute) {
      float span = float(frames[i + 1].minute - frames[i].minute);
      float t = span > 0.f ? float(m - frames[i].minute) / span : 0.f;
      return blend_palette(*frames[i].palette, *frames[i + 1].palette, t);
    }
  }
  return kNight;
}

void blend_box(int x, int y, int w, int h, unsigned rgb, float alpha) {
  alpha = std::clamp(alpha, 0.f, 1.f);
  if (w <= 0 || h <= 0 || alpha <= 0.02f)
    return;
  for (int j = std::max(y, 0); j < std::min(dashboard_y, y + h); ++j) {
    for (int i = std::max(x, 0); i < std::min(width, x + w); ++i) {
      lv_color_t cur = lv_color_make(
          static_cast<uint8_t>(((pixels[j][i] >> 11) & 31) * 255 / 31),
          static_cast<uint8_t>(((pixels[j][i] >> 5) & 63) * 255 / 63),
          static_cast<uint8_t>((pixels[j][i] & 31) * 255 / 31));
      unsigned base = (static_cast<unsigned>(cur.red) << 16) |
                      (static_cast<unsigned>(cur.green) << 8) |
                      static_cast<unsigned>(cur.blue);
      pixels[j][i] = lv_color_to_u16(lv_color_hex(mix(base, rgb, alpha)));
    }
  }
}

void draw_cloud(int x, int y, int w, unsigned color, float alpha) {
  blend_box(x, y, w, 6, color, alpha);
  blend_box(x + 4, y - 4, w - 10, 4, color, alpha * 0.9f);
  blend_box(x + 10, y - 6, w - 22, 2, color, alpha * 0.75f);
}

void landscape() {
  const SkyPalette p = palette_for_minutes(sky_minutes);
  const float glow_cx = p.orb_x - 24.f;
  const float glow_cy = p.orb_y + 21.f;
  for (int x = 0; x < width; x++) {
    float u = (x - 160) / 160.f;
    float far = 95 + 16 * std::cos(x * .036f) + 6 * std::sin(x * .1f);
    float near = 121 - 19 * u * u - 9 * std::sin(x * .056f);
    float ground = 139 - 5 * std::cos(x * .05f);
    for (int y = 0; y < dashboard_y; y++) {
      unsigned c = mix(p.sky_top, p.sky_horizon, (y + 6) / 132.f);
      float dx = (x - glow_cx) / 108.f, dy = (y - glow_cy) / 40.f;
      c = mix(c, p.glow_color, p.glow_strength * std::exp(-dx * dx - dy * dy));
      float orb = std::clamp(
          (22.f - std::hypot(x - p.orb_x, y - p.orb_y)) / 5.f, 0.f, 1.f);
      if (p.moon_crescent > 0.01f && orb > 0.f) {
        float cut = std::clamp(
            (18.f - std::hypot(x - (p.orb_x + 8.f), y - (p.orb_y - 4.f))) / 4.f,
            0.f, 1.f);
        orb *= (1.f - cut * p.moon_crescent);
      }
      c = mix(c, p.orb_color, p.orb_strength * orb);
      c = mix(c, p.far_hill, (y - far) / 12);
      c = mix(c, p.near_hill, (y - near) / 9);
      c = mix(c, p.ground, (y - ground) / 17);
      c = mix(c, p.vignette, u * u * 0.42f);
      pixels[y][x] = lv_color_to_u16(lv_color_hex(c));
    }
  }
  if (p.cloud_alpha > 0.02f) {
    draw_cloud(28, 56, 46, 0xc7dfee, p.cloud_alpha * 0.55f);
    draw_cloud(220, 82, 48, 0xc7dfee, p.cloud_alpha * 0.45f);
  }
  if (p.star_alpha > 0.02f) {
    for (int i = 0; i < 11; i++)
      blend_box(23 + (i * 73) % 276, 32 + i * i * 3 % 58, 2, 2, 0xcbd0e8,
                p.star_alpha * 0.85f);
    for (int x : {78, 251, 275, 52}) {
      int y = (x * 7) % 89 + 48;
      blend_box(x, y - 3, 2, 8, 0xf7e3b5, p.star_alpha);
      blend_box(x - 2, y, 6, 2, 0xf7e3b5, p.star_alpha);
    }
  }
  for (int j = 0; j < patch_height; j++)
    std::copy_n(&pixels[top + j][left], patch_width, backdrop[j]);
  for (int j = 0; j < btn_h; j++)
    std::copy_n(&pixels[btn_y + j][btn_x], btn_w, btn_backdrop[j]);
}

void draw_reload_button(unsigned frame) {
  for (int j = 0; j < btn_h; j++)
    std::copy_n(btn_backdrop[j], btn_w, &pixels[btn_y + j][btn_x]);

  const bool active = reloading || reload_flash || hovered == Action::Reload;
  const unsigned bg = active ? 0x2f3b5c : 0x262344;
  const unsigned border = active ? 0x7ce8ff : 0x5c5784;
  const unsigned fg = active ? 0x9cf2ff : 0xd9d4ef;

  // Rounded pixel pill (24x20)
  box(btn_x + 2, btn_y, btn_w - 4, 1, border);
  box(btn_x + 2, btn_y + btn_h - 1, btn_w - 4, 1, border);
  box(btn_x, btn_y + 2, 1, btn_h - 4, border);
  box(btn_x + btn_w - 1, btn_y + 2, 1, btn_h - 4, border);
  box(btn_x + 1, btn_y + 1, 1, 1, border);
  box(btn_x + btn_w - 2, btn_y + 1, 1, 1, border);
  box(btn_x + 1, btn_y + btn_h - 2, 1, 1, border);
  box(btn_x + btn_w - 2, btn_y + btn_h - 2, 1, 1, border);
  box(btn_x + 1, btn_y + 2, btn_w - 2, btn_h - 4, bg);
  box(btn_x + 2, btn_y + 1, btn_w - 4, btn_h - 2, bg);

  // 10x10 circular reload arrow centered inside the pill; spins when reloading.
  constexpr int ox = btn_x + 7, oy = btn_y + 5;
  const int phase = reloading ? static_cast<int>(frame % 4) : 0;
  auto put = [&](int x, int y) {
    int rx = x, ry = y;
    for (int r = 0; r < phase; ++r) {
      int nx = 9 - ry;
      int ny = rx;
      rx = nx;
      ry = ny;
    }
    box(ox + rx, oy + ry, 1, 1, fg);
  };

  // Top arc + right arrowhead
  for (int x = 2; x <= 7; ++x)
    put(x, 1);
  put(1, 2);
  put(8, 2);
  put(1, 3);
  put(1, 4);
  put(8, 3);
  put(7, 3);
  put(9, 2);
  put(8, 0);
  // Bottom arc
  for (int x = 2; x <= 7; ++x)
    put(x, 8);
  put(1, 7);
  put(8, 7);
  put(8, 6);
  put(8, 5);
}

void pet(unsigned frame, [[maybe_unused]] uint32_t ms) {
  bool blink = !happy && frame % 37 == 36;
  int glance = frame % 48 >= 40 ? 1 : 0;
  int sway = 0;
#ifdef EMERALD_DESKTOP
  if (hovered == Action::Pet && !happy) {
    const auto elapsed = ms - entered_at;
    blink = elapsed >= 2200;
    glance = gaze;
    if (elapsed < 375)
      sway = elapsed < 125 ? -2 : 1;
  }
#endif
  for (int j = 0; j < patch_height; j++)
    std::copy_n(backdrop[j], patch_width, &pixels[top + j][left]);

  // Ground shadow proportioned to the 32x32 sprite rendered at 3x3 (96x96).
  box(122, 154, 76, 6, 0x122239);
  box(130, 160, 60, 4, 0x122239);

  constexpr int scale = 3;
  constexpr int ox = (width - pet_sprite_size * scale) / 2;
  const int bob = happy ? 4 : (frame % 24 < 12 ? 2 : 0);
  const int oy = 74 - bob;

  const PetGrid sprite = compose_pet_sprite({blink, glance, happy});
  for (int y = 0; y < pet_sprite_size; ++y) {
    for (int x = 0; x < pet_sprite_size; ++x) {
      uint32_t rgb = 0;
      if (pet_palette_rgb(sprite[y][x], rgb)) {
        box(ox + x * scale + (y < 9 ? sway : 0), oy + y * scale, scale, scale,
            rgb);
      }
    }
  }

  if (happy) {
    constexpr int hx = 204;
    constexpr int hy = 72;
    box(hx + 1 * scale, hy, 2 * scale, scale, 0xff628c);
    box(hx + 4 * scale, hy, 2 * scale, scale, 0xff628c);
    for (int i = 0; i < 4; ++i) {
      box(hx + i * scale, hy + (i + 1) * scale, (7 - i * 2) * scale, scale,
          0xff628c);
    }
  }
}

lv_obj_t *label(int x, int y, const char *s, unsigned color,
                const lv_font_t *font) {
  auto *l = lv_label_create(lv_screen_active());
  lv_label_set_text(l, s);
  lv_obj_set_style_text_font(l, font, 0);
  lv_obj_set_style_text_color(l, lv_color_hex(color), 0);
  lv_obj_set_pos(l, x, y);
  return l;
}

void draw_meter_value(const MeterSlot &slot, WindowView view, bool available) {
  const unsigned active_color =
      available ? slot.color : mix(slot.color, 0x403953, 0.55f);
  box(slot.bar_x, slot.bar_y, 32, 7, 0x403953);
  const int remaining = view.remaining_percent();
  if (remaining >= 0) {
    box(slot.bar_x, slot.bar_y, (32 * remaining + 50) / 100, 7, active_color);
    lv_label_set_text(slot.value, (std::to_string(remaining) + "%").c_str());
    lv_obj_set_style_text_color(slot.value, lv_color_hex(active_color), 0);
  } else if (remaining == -2) {
    lv_label_set_text(slot.value, "...");
    lv_obj_set_style_text_color(slot.value, lv_color_hex(0x9b95b3), 0);
  } else {
    lv_label_set_text(slot.value, "-");
    lv_obj_set_style_text_color(slot.value, lv_color_hex(0x7c7696), 0);
  }
}

void init_meter(int index, int x, int y, const char *key, unsigned color) {
  auto *caption = label(x, y + 1, key, 0xd1cce5, &lv_font_montserrat_12);
  lv_obj_set_width(caption, 33);
  lv_obj_set_style_text_align(caption, LV_TEXT_ALIGN_RIGHT, 0);
  auto *value = label(x + 73, y + 1, "-", color, &lv_font_montserrat_12);
  lv_obj_set_width(value, 35);
  lv_obj_set_style_text_align(value, LV_TEXT_ALIGN_RIGHT, 0);
  meters[index] = {x + 38, y + 5, color, value};
}

void init_usage_row(int row, const char *name, unsigned color) {
  int y = dashboard_y + 3 + row * 21;
  label(7, y, name, color, &lv_font_montserrat_14);
  init_meter(row * 2, 88, y, "5h", color);
  init_meter(row * 2 + 1, 205, y, "7d", color);
}

void apply_badge(const DashboardUsage &usage) {
  const char *text = "DEMO";
  unsigned color = 0xffda9d;
  if (usage.reloading) {
    text = "SYNC...";
    color = 0x7ce8ff;
  } else if (usage.live && usage.offline) {
    text = "OFFLINE";
    color = 0xff8a80;
  } else if (usage.live) {
    text = "LIVE";
    color = 0x66edb0;
  }
  lv_label_set_text(badge, text);
  lv_obj_set_style_text_color(badge, lv_color_hex(color), 0);
}
Action touch_target(int x, int y) {
  if (x >= btn_x - 6 && x < btn_x + btn_w + 6 && y >= btn_y - 4 &&
      y < btn_y + btn_h + 6)
    return Action::Reload;
  if (x >= 96 && x < 224 && y >= 48 && y < 168)
    return Action::Pet;
  return Action::None;
}

#ifdef EMERALD_DESKTOP
int meter_at(int x, int y) {
  for (int i = 0; i < 6; ++i) {
    const int dx = x - (meters[i].bar_x - 38), dy = y - (meters[i].bar_y - 5);
    if (dx >= 0 && dx < 108 && dy >= 0 && dy < 19)
      return i;
  }
  return -1;
}

std::string reset_hint(int index) {
  const ProviderUsage *providers[] = {
      &current_usage.codex, &current_usage.claude, &current_usage.antigravity};
  const auto &p = *providers[index / 2];
  const auto window = index % 2 ? p.secondary : p.primary;
  if (!current_usage.live)
    return "Demo data";
  if (current_usage.offline)
    return "Offline";
  if (window.used_percent == -2)
    return "Awaiting update";
  std::time_t reset = window.resets_at;
  std::tm local{};
  char time[32];
  if (!p.available || reset <= 0 || !localtime_r(&reset, &local) ||
      !std::strftime(time, sizeof(time), "Resets %a %H:%M", &local))
    return "Reset time unavailable";
  return time;
}

void update_hint() {
  if (hovered_meter < 0 && hovered != Action::Rename &&
      hovered != Action::Reload) {
    if (hint)
      lv_obj_add_flag(hint, LV_OBJ_FLAG_HIDDEN);
    return;
  }
  if (!hint) {
    hint = label(0, 0, "", 0xffffff, &lv_font_montserrat_12);
    lv_obj_set_style_bg_color(hint, lv_color_hex(0x19192e), 0);
    lv_obj_set_style_bg_opa(hint, LV_OPA_COVER, 0);
    lv_obj_set_style_pad_all(hint, 5, 0);
    lv_obj_set_style_radius(hint, 4, 0);
  }
  lv_obj_remove_flag(hint, LV_OBJ_FLAG_HIDDEN);
  const bool rename = hovered == Action::Rename;
  lv_label_set_text(hint, hovered_meter >= 0 ? reset_hint(hovered_meter).c_str()
                          : rename           ? "Rename pet"
                                             : "Refresh usage");
  if (hovered_meter >= 0) {
    lv_obj_align(hint, LV_ALIGN_TOP_MID, 0, 42);
    return;
  }
  lv_obj_align(hint, rename ? LV_ALIGN_TOP_LEFT : LV_ALIGN_TOP_RIGHT,
               rename ? 10 : -8, 34);
}
#endif
} // namespace

void show_name(const std::string &name) {
  lv_label_set_text(title, name.c_str());
}

void set_local_minutes(int minutes_since_midnight) {
  int normalized = ((minutes_since_midnight % 1440) + 1440) % 1440;
  if (normalized == sky_minutes)
    return;
  sky_minutes = normalized;
  if (!mounted)
    return;
  landscape();
  pet(last_frame, last_frame * 125);
  draw_reload_button(last_frame);
  lv_obj_invalidate(canvas);
}

void update_usage(const DashboardUsage &usage) {
  reloading = usage.reloading;
#ifdef EMERALD_DESKTOP
  current_usage = usage;
  update_hint();
#endif
  apply_badge(usage);
  draw_meter_value(meters[0], usage.codex.primary, usage.codex.available);
  draw_meter_value(meters[1], usage.codex.secondary, usage.codex.available);
  draw_meter_value(meters[2], usage.claude.primary, usage.claude.available);
  draw_meter_value(meters[3], usage.claude.secondary, usage.claude.available);
  draw_meter_value(meters[4], usage.antigravity.primary,
                   usage.antigravity.available);
  draw_meter_value(meters[5], usage.antigravity.secondary,
                   usage.antigravity.available);
  draw_reload_button(0);
  lv_obj_invalidate(canvas);
}

#ifdef EMERALD_DESKTOP
Action hover(int x, int y, uint32_t ms) {
  Action target = touch_target(x, y);
  // Keep the larger touch padding on the board. A mouse can aim at the sprite.
  if (target == Action::Pet && (x < 112 || x >= 208 || y < 80 || y >= 160))
    target = Action::None;
  if (x >= 9 && x < 222 && y >= 4 && y < 31) {
    lv_obj_update_layout(title);
    if (x < lv_obj_get_x2(title) + 5)
      target = Action::Rename;
  }
  const int meter = meter_at(x, y);
  gaze = (x > 168) - (x < 152);
  if (target != hovered || meter != hovered_meter) {
    if (target == Action::Rename || hovered == Action::Rename)
      lv_obj_set_style_text_color(
          title, lv_color_hex(target == Action::Rename ? 0xffffff : 0x89ffca),
          0);
    hovered = target;
    hovered_meter = meter;
    entered_at = ms;
    update_hint();
  }
  return hovered;
}

Action click(int x, int y, uint32_t ms) {
  const auto target = hover(x, y, ms);
  if (target == Action::Rename || target == Action::None)
    return target;
  return tap(x, y, ms);
}
#endif

Action tap(int x, int y, uint32_t ms) {
  const auto target = touch_target(x, y);
  if (target == Action::Reload) {
    reload_pressed_at = ms;
    reload_flash = true;
    return Action::Reload;
  }
  if (target == Action::Pet) {
    tapped = ms;
    happy = true;
    return Action::Pet;
  }
  return Action::None;
}

void tick(uint32_t ms) {
  if (happy && ms - tapped >= 900)
    happy = false;
  if (reload_flash && ms - reload_pressed_at >= 250)
    reload_flash = false;

  const unsigned frame = ms / 125;
  last_frame = frame;
  pet(frame, ms);
  draw_reload_button(frame);
  lv_obj_invalidate(canvas);
}

void mount(const DashboardUsage &initial) {
  canvas = lv_canvas_create(lv_screen_active());
  lv_canvas_set_buffer(canvas, pixels, width, height, LV_COLOR_FORMAT_RGB565);
  landscape();
  box(0, dashboard_y, width, height - dashboard_y, 0x19192e);
  title =
      label(13, 8, default_pet_name.data(), 0x89ffca, &lv_font_montserrat_16);
#ifdef ESP_PLATFORM
  // Leave space for the board's speaker control, even with a long pet name.
  lv_obj_set_width(title, 174);
  lv_label_set_long_mode(title, LV_LABEL_LONG_DOT);
#endif
  badge = label(222, 10, "DEMO", 0xffda9d, &lv_font_montserrat_12);
  lv_obj_set_width(badge, 60);
  lv_obj_set_style_text_align(badge, LV_TEXT_ALIGN_RIGHT, 0);

  init_usage_row(0, "Codex", 0x66edb0);
  init_usage_row(1, "Claude", 0xffbb86);
  init_usage_row(2, "Antigravity", 0xbba8ff);

  mounted = true;
  update_usage(initial);
  tick(0);
}
} // namespace emerald
