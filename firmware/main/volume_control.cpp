#include "volume_control.hpp"
#include "storage.hpp"
#include "volume.hpp"
#include <lvgl.h>

namespace emerald::fw {
namespace {
constexpr auto &levels = volume_levels;
constexpr int left = 10, top = 42, cell = 50, height = 44;
constexpr int count = sizeof(levels) / sizeof(levels[0]);
lv_obj_t *icon, *panel, *options[count];
uint32_t opened_at, visible_ms;

void update(uint8_t volume) {
  lv_label_set_text(icon, !volume        ? LV_SYMBOL_MUTE
                          : volume <= 25 ? LV_SYMBOL_VOLUME_MID
                                         : LV_SYMBOL_VOLUME_MAX);
  for (int i = 0; i < count; ++i) {
    const bool selected = levels[i] == volume;
    lv_obj_set_style_bg_color(options[i],
                              lv_color_hex(selected ? 0x86efc1 : 0x262344), 0);
    lv_obj_set_style_text_color(
        options[i], lv_color_hex(selected ? 0x10251f : 0xffffff), 0);
  }
}

lv_obj_t *button(lv_obj_t *parent, int x, int y, int w, int h) {
  auto *label = lv_label_create(parent);
  lv_obj_set_pos(label, x, y);
  lv_obj_set_size(label, w, h);
  lv_obj_set_style_text_font(label, &lv_font_montserrat_12, 0);
  lv_obj_set_style_text_align(label, LV_TEXT_ALIGN_CENTER, 0);
  lv_obj_set_style_pad_top(label, (h - lv_font_montserrat_12.line_height) / 2,
                           0);
  lv_obj_set_style_radius(label, 4, 0);
  lv_obj_set_style_bg_opa(label, LV_OPA_COVER, 0);
  return label;
}
} // namespace

void mount_volume_control() {
  icon = button(lv_screen_active(), 194, 6, 28, 20);
  lv_obj_set_style_bg_color(icon, lv_color_hex(0x262344), 0);
  lv_obj_set_style_text_color(icon, lv_color_hex(0xd9d4ef), 0);
  panel = lv_obj_create(lv_screen_active());
  lv_obj_remove_style_all(panel);
  lv_obj_set_pos(panel, left - 4, top - 4);
  lv_obj_set_size(panel, count * cell + 8, height + 8);
  lv_obj_set_style_bg_color(panel, lv_color_hex(0x19192e), 0);
  lv_obj_set_style_bg_opa(panel, LV_OPA_COVER, 0);
  lv_obj_set_style_radius(panel, 7, 0);
  lv_obj_add_flag(panel, LV_OBJ_FLAG_HIDDEN);
  for (int i = 0; i < count; ++i) {
    options[i] = button(panel, 6 + i * cell, 6, cell - 4, height - 4);
    if (levels[i])
      lv_label_set_text_fmt(options[i], "%d%%", levels[i]);
    else
      lv_label_set_text(options[i], "Off");
  }
  update(storage_volume());
}

bool volume_control(uint32_t now, bool tapped, int x, int y) {
  if (!lv_obj_has_flag(panel, LV_OBJ_FLAG_HIDDEN)) {
    if (tapped && x >= left && x < left + count * cell && y >= top &&
        y < top + height) {
      const auto level = levels[(x - left) / cell];
      if (storage_save_volume(level)) {
        update(level);
        opened_at = now;
        visible_ms = 800; // Briefly show the new selection before dismissing.
      } else {
        lv_label_set_text(icon, "!");
      }
    } else if (tapped || now - opened_at >= visible_ms) {
      lv_obj_add_flag(panel, LV_OBJ_FLAG_HIDDEN);
    }
    return tapped;
  }
  if (!tapped || x < 188 || x >= 228 || y >= 36)
    return false;
  opened_at = now;
  visible_ms = 5000;
  lv_obj_remove_flag(panel, LV_OBJ_FLAG_HIDDEN);
  return true;
}
} // namespace emerald::fw
