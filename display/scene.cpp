#include "scene.hpp"
#include "defaults.hpp"
#include <algorithm>
#include <cmath>
#include <lvgl.h>

namespace emerald {
namespace {
alignas(4) uint16_t pixels[height][width];
lv_obj_t *canvas, *title, *badge;
uint32_t tapped = 0;
uint32_t reload_pressed_at = 0;
bool happy = false;
bool reload_flash = false;
DashboardUsage current_usage;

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
uint16_t backdrop[patch_height][patch_width];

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

void landscape() {
  for (int x = 0; x < width; x++) {
    float u = (x - 160) / 160.f;
    float far = 95 + 16 * std::cos(x * .036f) + 6 * std::sin(x * .1f);
    float near = 121 - 19 * u * u - 9 * std::sin(x * .056f);
    float ground = 139 - 5 * std::cos(x * .05f);
    for (int y = 0; y < dashboard_y; y++) {
      unsigned c = mix(0x211e40, 0xa86f93, (y + 6) / 132.f);
      float dx = (x - 223) / 108.f, dy = (y - 104) / 40.f;
      c = mix(c, 0xffad80, 0.78f * std::exp(-dx * dx - dy * dy));
      c = mix(c, 0xffdfa4,
              0.70f * std::clamp((22.f - std::hypot(x - 247.f, y - 83.f)) / 5.f,
                                 0.f, 1.f));
      c = mix(c, 0x49416c, (y - far) / 12);
      c = mix(c, 0x323254, (y - near) / 9);
      c = mix(c, 0x1b203d, (y - ground) / 17);
      c = mix(c, 0x211b3a, u * u * 0.42f);
      pixels[y][x] = lv_color_to_u16(lv_color_hex(c));
    }
  }
  for (int i = 0; i < 11; i++)
    box(23 + (i * 73) % 276, 32 + i * i * 3 % 58, 2, 2, 0xb9a3c0);
  for (int x : {78, 251, 275, 52}) {
    int y = (x * 7) % 89 + 48;
    box(x, y - 3, 2, 8, 0xf7d5a4);
    box(x - 2, y, 6, 2, 0xf7d5a4);
  }
  for (int j = 0; j < patch_height; j++)
    std::copy_n(&pixels[top + j][left], patch_width, backdrop[j]);
  for (int j = 0; j < btn_h; j++)
    std::copy_n(&pixels[btn_y + j][btn_x], btn_w, btn_backdrop[j]);
}

void draw_reload_button(unsigned frame) {
  for (int j = 0; j < btn_h; j++)
    std::copy_n(btn_backdrop[j], btn_w, &pixels[btn_y + j][btn_x]);

  const bool active = current_usage.reloading || reload_flash;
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
  const int phase = current_usage.reloading ? static_cast<int>(frame % 4) : 0;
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

void pet(unsigned frame) {
  const bool blink = !happy && frame % 37 == 36;
  for (int j = 0; j < patch_height; j++)
    std::copy_n(backdrop[j], patch_width, &pixels[top + j][left]);
  constexpr unsigned ink = 0x0b1931, dark = 0x087f70, green = 0x10bb87,
                     mint = 0x49f2ad, light = 0xabffca;
  box(106, 154, 108, 8, 0x122239);
  box(115, 162, 90, 4, 0x122239);
  const int base = 159 - (happy ? 4 : (frame % 24 < 12 ? 2 : 0));
  auto block = [&](int x, int y, int w, int h, unsigned color) {
    box(160 + 4 * x, base + 4 * y, w * 4, h * 4, color);
  };
  // Half-width of each four-pixel row, from the base to the crown.
  constexpr int w[] = {7,  11, 13, 14, 15, 15, 15, 15, 14, 14,
                       13, 13, 12, 12, 11, 10, 9,  8,  6,  4};
  constexpr int h = sizeof(w) / sizeof(w[0]);
  constexpr int n = h - 1;
  // crisp dark outline
  for (int i = 0; i < h; i++)
    block(-w[i] - 1, -i - 1, 2 * w[i] + 2, 3, ink);
  for (int i = 0; i < h; i++) {
    block(-w[i], -i, 2 * w[i], 1, dark);
    if (i >= 2)
      block(-w[i], -i, 2 * w[i] - 1, 1, green);
    if (i >= 4)
      block(-w[i] + 1, -i, 2 * w[i] - 3, 1, mint);
    if (i >= n - 3)
      block(-w[i], -i, 2 * w[i] - 1, 1, light);
  }
  block(-w[n - 3] + 2, -n + 3, 2 * w[n - 3] - 4, 1, mint);
  block(-w[n - 4] + 2, -n + 4, 3, 1, 0xe9fff0);
  block(-w[n - 5] + 1, -n + 5, 2, 2, 0xe9fff0);
  // Two leaves on a short stem.
  auto leaf = [&](int x, int y, int a, int d, unsigned c) {
    block(x, y - n, a, d, c);
  };
  leaf(-1, -5, 3, 6, ink);
  leaf(0, -4, 1, 4, dark);
  leaf(-7, -7, 6, 4, ink);
  leaf(-6, -6, 6, 4, ink);
  leaf(-4, -5, 5, 4, ink);
  leaf(-6, -6, 4, 2, 0xc4fa66);
  leaf(-5, -5, 4, 2, 0x84dc46);
  leaf(-3, -4, 3, 2, 0x52b844);
  leaf(1, -7, 6, 5, ink);
  leaf(3, -8, 6, 4, ink);
  leaf(2, -6, 6, 3, ink);
  leaf(2, -6, 5, 3, 0x8bdd40);
  leaf(4, -7, 4, 2, 0xe5ff89);
  leaf(2, -4, 3, 1, 0x50b644);
  constexpr int y = -9;
  for (int s : {-1, 1}) {
    int x = s * 6;
    // Half-lidded eyes, with a brief sideways glance.
    block(x - 2, y - 1, 4, 1, ink);
    if (!blink) {
      const int glance = !happy && frame % 48 >= 40 ? 1 : 0;
      block(x - 1 + glance, y, 2, 2, ink);
    }
    block(s * 8 - 1, y + 2, 2, 1, happy ? 0xff8791 : 0xffab9a);
  }
  block(-1, y + 2, 2, 1, ink);
  if (happy) {
    block(1, y + 1, 1, 1, ink);
    for (int i = 0; i < 4; i++)
      block(13 + i, -24 + i, 7 - i * 2, 1, 0xff628c);
    block(14, -25, 2, 1, 0xff628c);
    block(17, -25, 2, 1, 0xff628c);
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
  if (view.used_percent >= 0) {
    int clamped = std::clamp(view.used_percent, 0, 100);
    box(slot.bar_x, slot.bar_y, (32 * clamped + 50) / 100, 7, active_color);
    lv_label_set_text(slot.value, (std::to_string(clamped) + "%").c_str());
    lv_obj_set_style_text_color(slot.value, lv_color_hex(active_color), 0);
  } else if (view.used_percent == -2) {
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
} // namespace

void show_name(const std::string &name) {
  lv_label_set_text(title, name.c_str());
}

void update_usage(const DashboardUsage &usage) {
  current_usage = usage;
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

Action tap(int x, int y, uint32_t ms) {
  if (x >= btn_x - 6 && x < btn_x + btn_w + 6 && y >= btn_y - 4 &&
      y < btn_y + btn_h + 6) {
    reload_pressed_at = ms;
    reload_flash = true;
    return Action::Reload;
  }
  if (x >= 96 && x < 224 && y >= 48 && y < 168) {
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
  pet(frame);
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
  badge = label(222, 10, "DEMO", 0xffda9d, &lv_font_montserrat_12);
  lv_obj_set_width(badge, 60);
  lv_obj_set_style_text_align(badge, LV_TEXT_ALIGN_RIGHT, 0);

  init_usage_row(0, "Codex", 0x66edb0);
  init_usage_row(1, "Claude", 0xffbb86);
  init_usage_row(2, "Antigravity", 0xbba8ff);

  update_usage(initial);
  tick(0);
}
} // namespace emerald
