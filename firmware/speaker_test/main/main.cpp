#include "pins.hpp"
#include "speaker.hpp"
#include <esp_log.h>

extern "C" void app_main() {
  constexpr char tag[] = "speaker";
  constexpr uint8_t dacControl = 0x31, muteBits = 0x60;
  i2c_master_dev_handle_t codec;
  i2c_master_bus_config_t busCfg{};
  busCfg.i2c_port = I2C_NUM_0;
  busCfg.sda_io_num = emerald::pins::kTouchSda;
  busCfg.scl_io_num = emerald::pins::kTouchScl;
  busCfg.clk_source = I2C_CLK_SRC_DEFAULT;
  busCfg.glitch_ignore_cnt = 7;
  busCfg.flags.enable_internal_pullup = true;
  i2c_master_bus_handle_t bus;
  ESP_ERROR_CHECK(i2c_new_master_bus(&busCfg, &bus));
  i2c_device_config_t dev{};
  dev.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  dev.device_address = 0x18;
  dev.scl_speed_hz = 100000;
  ESP_ERROR_CHECK(i2c_master_bus_add_device(bus, &dev, &codec));

  // Reproduce a previous run leaving the codec muted.
  uint8_t reg = 0;
  ESP_ERROR_CHECK(
      i2c_master_transmit_receive(codec, &dacControl, 1, &reg, 1, 100));
  const uint8_t pair[] = {dacControl, static_cast<uint8_t>(reg | muteBits)};
  ESP_ERROR_CHECK(i2c_master_transmit(codec, pair, 2, 100));
  ESP_ERROR_CHECK(
      i2c_master_transmit_receive(codec, &dacControl, 1, &reg, 1, 100));
  ESP_ERROR_CHECK(i2c_master_bus_rm_device(codec));
  if ((reg & muteBits) == muteBits && emerald::fw::play_chime(bus))
    ESP_LOGI(tag, "Chime sent");
  else
    ESP_LOGE(tag, "Speaker check failed");
}
