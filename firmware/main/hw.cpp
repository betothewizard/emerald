#include "hw.hpp"
#include "defaults.hpp"
#include "pins.hpp"
#include <algorithm>
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <driver/ledc.h>
#include <driver/spi_master.h>
#include <esp_lcd_ili9341.h>
#include <esp_lcd_panel_io.h>
#include <esp_lcd_panel_ops.h>
#include <esp_lcd_panel_vendor.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <lvgl.h>
#include <sdkconfig.h>

namespace emerald::fw {
namespace {
constexpr const char *kTag = "emerald_hw";
constexpr spi_host_device_t kLcdHost = SPI2_HOST;
constexpr int kLcdClockHz = 40 * 1000 * 1000;
constexpr int kDrawBufferLines = 40;

esp_lcd_panel_handle_t panel_handle = nullptr;
esp_lcd_panel_io_handle_t io_handle = nullptr;
i2c_master_bus_handle_t i2c_bus = nullptr;
i2c_master_dev_handle_t touch_dev = nullptr;

bool init_backlight() {
  ledc_timer_config_t timer_cfg = {};
  timer_cfg.speed_mode = LEDC_LOW_SPEED_MODE;
  timer_cfg.duty_resolution = LEDC_TIMER_8_BIT;
  timer_cfg.timer_num = LEDC_TIMER_0;
  timer_cfg.freq_hz = 5000;
  timer_cfg.clk_cfg = LEDC_AUTO_CLK;
  if (ledc_timer_config(&timer_cfg) != ESP_OK)
    return false;

  ledc_channel_config_t ch_cfg = {};
  ch_cfg.gpio_num = pins::kLcdBacklight;
  ch_cfg.speed_mode = LEDC_LOW_SPEED_MODE;
  ch_cfg.channel = LEDC_CHANNEL_0;
  ch_cfg.intr_type = LEDC_INTR_DISABLE;
  ch_cfg.timer_sel = LEDC_TIMER_0;
  ch_cfg.duty = CONFIG_EMERALD_BACKLIGHT_LEVEL;
  ch_cfg.hpoint = 0;
  return ledc_channel_config(&ch_cfg) == ESP_OK;
}

bool init_display() {
  spi_bus_config_t bus_cfg = {};
  bus_cfg.sclk_io_num = pins::kLcdSclk;
  bus_cfg.mosi_io_num = pins::kLcdMosi;
  bus_cfg.miso_io_num = pins::kLcdMiso;
  bus_cfg.quadwp_io_num = -1;
  bus_cfg.quadhd_io_num = -1;
  bus_cfg.max_transfer_sz =
      emerald::width * kDrawBufferLines * static_cast<int>(sizeof(uint16_t));
  if (spi_bus_initialize(kLcdHost, &bus_cfg, SPI_DMA_CH_AUTO) != ESP_OK) {
    ESP_LOGE(kTag, "SPI bus init failed");
    return false;
  }

  esp_lcd_panel_io_spi_config_t io_cfg = {};
  io_cfg.cs_gpio_num = pins::kLcdCs;
  io_cfg.dc_gpio_num = pins::kLcdDc;
  io_cfg.spi_mode = 0;
  io_cfg.pclk_hz = kLcdClockHz;
  io_cfg.trans_queue_depth = 10;
  io_cfg.lcd_cmd_bits = 8;
  io_cfg.lcd_param_bits = 8;
  if (esp_lcd_new_panel_io_spi(static_cast<esp_lcd_spi_bus_handle_t>(kLcdHost),
                               &io_cfg, &io_handle) != ESP_OK) {
    ESP_LOGE(kTag, "LCD panel IO init failed");
    return false;
  }

  esp_lcd_panel_dev_config_t panel_cfg = {};
  panel_cfg.reset_gpio_num = pins::kLcdRst;
  panel_cfg.rgb_ele_order = LCD_RGB_ELEMENT_ORDER_BGR;
  panel_cfg.bits_per_pixel = 16;
  if (esp_lcd_new_panel_ili9341(io_handle, &panel_cfg, &panel_handle) !=
      ESP_OK) {
    ESP_LOGE(kTag, "ILI9341 driver init failed");
    return false;
  }

  ESP_ERROR_CHECK(esp_lcd_panel_reset(panel_handle));
  ESP_ERROR_CHECK(esp_lcd_panel_init(panel_handle));
  ESP_ERROR_CHECK(esp_lcd_panel_invert_color(panel_handle, true));
  // After swapping axes, the ILI9341 MY bit would mirror landscape text
  // horizontally.
  ESP_ERROR_CHECK(esp_lcd_panel_swap_xy(panel_handle, true));
  ESP_ERROR_CHECK(esp_lcd_panel_mirror(panel_handle, false, false));
  ESP_ERROR_CHECK(esp_lcd_panel_disp_on_off(panel_handle, true));
  return true;
}

bool init_touch() {
  gpio_config_t rst_cfg = {};
  rst_cfg.pin_bit_mask = 1ULL << pins::kTouchRst;
  rst_cfg.mode = GPIO_MODE_OUTPUT;
  gpio_config(&rst_cfg);
  gpio_set_level(pins::kTouchRst, 0);
  vTaskDelay(pdMS_TO_TICKS(10));
  gpio_set_level(pins::kTouchRst, 1);
  vTaskDelay(pdMS_TO_TICKS(50));

  i2c_master_bus_config_t bus_cfg = {};
  bus_cfg.i2c_port = I2C_NUM_0;
  bus_cfg.sda_io_num = pins::kTouchSda;
  bus_cfg.scl_io_num = pins::kTouchScl;
  bus_cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  bus_cfg.glitch_ignore_cnt = 7;
  bus_cfg.flags.enable_internal_pullup = true;
  if (i2c_new_master_bus(&bus_cfg, &i2c_bus) != ESP_OK) {
    ESP_LOGW(kTag, "Touch I2C bus init failed");
    return false;
  }

  i2c_device_config_t dev_cfg = {};
  dev_cfg.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  dev_cfg.device_address = pins::kTouchI2cAddr;
  dev_cfg.scl_speed_hz = 400000;
  if (i2c_master_bus_add_device(i2c_bus, &dev_cfg, &touch_dev) != ESP_OK) {
    ESP_LOGW(kTag, "FT6336G I2C device registration failed");
    return false;
  }
  return true;
}
} // namespace

i2c_master_bus_handle_t hw_i2c_bus() { return i2c_bus; }

bool hw_init() {
  gpio_config_t boot_cfg = {};
  boot_cfg.pin_bit_mask = 1ULL << pins::kBootButton;
  boot_cfg.mode = GPIO_MODE_INPUT;
  boot_cfg.pull_up_en = GPIO_PULLUP_ENABLE;
  gpio_config(&boot_cfg);

  if (!init_display())
    return false;
  if (!init_backlight())
    ESP_LOGW(kTag, "Backlight PWM init failed");
  init_touch();
  return true;
}

void hw_flush_rgb565(int x1, int y1, int x2, int y2, uint16_t *pixels) {
  if (!panel_handle || !pixels)
    return;
  const uint32_t count = static_cast<uint32_t>((x2 - x1 + 1) * (y2 - y1 + 1));
  lv_draw_sw_rgb565_swap(pixels, count);
  ESP_ERROR_CHECK(
      esp_lcd_panel_draw_bitmap(panel_handle, x1, y1, x2 + 1, y2 + 1, pixels));
  // Drain SPI DMA without sending a command before LVGL reuses its only buffer.
  ESP_ERROR_CHECK(esp_lcd_panel_io_tx_param(io_handle, -1, nullptr, 0));
}

void hw_set_brightness(uint8_t level) {
  ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, level);
  ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
}

bool hw_read_touch(int &x, int &y) {
  if (!touch_dev)
    return false;
  // FT6336G: reg 0x02 = touch count, 0x03..0x06 = first touch X/Y (12-bit)
  const uint8_t reg = 0x02;
  uint8_t buf[5] = {};
  if (i2c_master_transmit_receive(touch_dev, &reg, 1, buf, sizeof(buf), 20) !=
      ESP_OK) {
    return false;
  }
  const uint8_t fingers = buf[0] & 0x0F;
  if (fingers == 0 || fingers > 2)
    return false;

  const int rx = ((buf[1] & 0x0F) << 8) | buf[2];
  const int ry = ((buf[3] & 0x0F) << 8) | buf[4];
  // The FT6336G reports portrait coordinates independently of LCD scan order.
  x = std::clamp(ry, 0, emerald::width - 1);
  y = std::clamp(emerald::height - 1 - rx, 0, emerald::height - 1);
  return true;
}

} // namespace emerald::fw
