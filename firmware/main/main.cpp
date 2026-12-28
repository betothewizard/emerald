#include "defaults.hpp"
#include "hw.hpp"
#include "net.hpp"
#include "scene.hpp"
#include "setup.hpp"
#include "storage.hpp"
#include "volume_control.hpp"
#include <esp_heap_caps.h>
#include <esp_log.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <lvgl.h>
#include <sdkconfig.h>

namespace {
constexpr const char *kTag = "emerald";
constexpr int kDrawBufferLines = 40;

uint32_t lvgl_tick_ms() {
  return static_cast<uint32_t>(esp_timer_get_time() / 1000ULL);
}

void lvgl_flush_cb(lv_display_t *disp, const lv_area_t *area, uint8_t *px_map) {
  emerald::fw::hw_flush_rgb565(area->x1, area->y1, area->x2, area->y2,
                               reinterpret_cast<uint16_t *>(px_map));
  lv_display_flush_ready(disp);
}
} // namespace

extern "C" void app_main(void) {
  emerald::fw::storage_init();
  if (!emerald::fw::hw_init()) {
    ESP_LOGE(kTag, "Hardware initialization failed");
    return;
  }

  lv_init();
  lv_tick_set_cb(lvgl_tick_ms);

  const size_t draw_buf_bytes =
      emerald::width * kDrawBufferLines * sizeof(uint16_t);
  void *draw_buf =
      heap_caps_malloc(draw_buf_bytes, MALLOC_CAP_DMA | MALLOC_CAP_INTERNAL);
  if (!draw_buf) {
    ESP_LOGE(kTag, "Failed to allocate LVGL DMA draw buffer");
    return;
  }

  auto *disp = lv_display_create(emerald::width, emerald::height);
  lv_display_set_buffers(disp, draw_buf, nullptr, draw_buf_bytes,
                         LV_DISPLAY_RENDER_MODE_PARTIAL);
  lv_display_set_flush_cb(disp, lvgl_flush_cb);

  emerald::DashboardUsage initial;
  const bool has_companion = emerald::fw::net_start();
  initial.live = has_companion;
  initial.reloading = has_companion;
  emerald::mount(initial);
  emerald::show_name(emerald::fw::storage_load_pet_name());

  emerald::fw::mount_volume_control();
  ESP_LOGI(kTag, "Speaker level %u%%",
           static_cast<unsigned>(emerald::fw::storage_volume()));
  bool was_touching = false;
  uint32_t last_anim_ms = 0;

  for (;;) {
    const uint32_t now_ms = lvgl_tick_ms();
    emerald::fw::setup_check_button(now_ms);

    int tx = 0, ty = 0;
    const bool touching = emerald::fw::hw_read_touch(tx, ty);
    const bool tapped = touching && !was_touching;
    const bool handled = emerald::fw::volume_control(now_ms, tapped, tx, ty);
    if (tapped && !handled) {
      if (emerald::tap(tx, ty, now_ms) == emerald::Action::Reload) {
        emerald::fw::net_trigger_reload();
      }
    }
    was_touching = touching;

    int local_mins = 0;
    if (emerald::fw::net_local_minutes(local_mins)) {
      emerald::set_local_minutes(local_mins);
    }

    emerald::DashboardUsage updated;
    if (emerald::fw::net_take_usage_update(updated)) {
      emerald::update_usage(updated);
    }

    if (now_ms - last_anim_ms >= 125) {
      emerald::tick(now_ms);
      last_anim_ms = now_ms;
    }

    lv_timer_handler();
    vTaskDelay(pdMS_TO_TICKS(16));
  }
}
