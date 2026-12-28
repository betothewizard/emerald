#include "speaker.hpp"
#include <algorithm>
#include <cstring>
#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <driver/i2s_std.h>
#include <esp_check.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

namespace emerald::fw {
namespace {
constexpr char tag[] = "speaker";
constexpr gpio_num_t amp = GPIO_NUM_1; // FM8002E shutdown, active high
constexpr uint8_t dacControl = 0x31;
constexpr uint8_t muteBits = 0x60;
constexpr uint8_t volume = 0xaf;
constexpr int rate = 24000;
constexpr int frames = rate / 100;
extern const uint8_t pcmStart[] asm("_binary_done_pcm_start");
extern const uint8_t pcmEnd[] asm("_binary_done_pcm_end");

i2c_master_dev_handle_t codec;
i2s_chan_handle_t tx;

esp_err_t readReg(uint8_t reg, uint8_t &value) {
  return i2c_master_transmit_receive(codec, &reg, 1, &value, 1, 100);
}

esp_err_t writeReg(uint8_t reg, uint8_t value) {
  const uint8_t pair[] = {reg, value};
  return i2c_master_transmit(codec, pair, sizeof(pair), 100);
}

esp_err_t initBus(i2c_master_bus_handle_t bus) {
  if (!codec) {
    i2c_device_config_t dev{};
    dev.dev_addr_length = I2C_ADDR_BIT_LEN_7;
    dev.device_address = 0x18;
    dev.scl_speed_hz = 100000;
    ESP_RETURN_ON_ERROR(i2c_master_bus_add_device(bus, &dev, &codec), tag,
                        "codec");
  }
  if (tx)
    return ESP_OK;
  uint8_t hi = 0, lo = 0;
  if (readReg(0xfd, hi) != ESP_OK || readReg(0xfe, lo) != ESP_OK ||
      hi != 0x83 || lo != 0x11)
    return ESP_ERR_NOT_FOUND;
  i2s_chan_config_t channel =
      I2S_CHANNEL_DEFAULT_CONFIG(I2S_NUM_0, I2S_ROLE_MASTER);
  channel.auto_clear = true;
  channel.dma_desc_num = 4;
  channel.dma_frame_num = frames;
  ESP_RETURN_ON_ERROR(i2s_new_channel(&channel, &tx, nullptr), tag, "I2S");
  i2s_std_config_t audio{};
  audio.clk_cfg.sample_rate_hz = rate;
  audio.clk_cfg.clk_src = I2S_CLK_SRC_DEFAULT;
  audio.clk_cfg.mclk_multiple = I2S_MCLK_MULTIPLE_256;
  audio.slot_cfg = I2S_STD_PHILIPS_SLOT_DEFAULT_CONFIG(I2S_DATA_BIT_WIDTH_16BIT,
                                                       I2S_SLOT_MODE_STEREO);
  audio.gpio_cfg.mclk = GPIO_NUM_4;
  audio.gpio_cfg.bclk = GPIO_NUM_5;
  audio.gpio_cfg.ws = GPIO_NUM_7;
  audio.gpio_cfg.dout = GPIO_NUM_8;
  audio.gpio_cfg.din = I2S_GPIO_UNUSED;
  esp_err_t err = i2s_channel_init_std_mode(tx, &audio);
  if (err != ESP_OK) {
    i2s_del_channel(tx);
    tx = nullptr;
  }
  return err;
}

esp_err_t initCodec() {
  ESP_RETURN_ON_ERROR(writeReg(0, 0x1f), tag, "codec reset");
  vTaskDelay(pdMS_TO_TICKS(30));
  // ES8311 slave, MCLK = 256 * 24 kHz, 16-bit Philips I2S.
  constexpr uint8_t setup[][2] = {
      {0, 0},
      {0, 0x80},
      {1, 0x3f},
      {2, 0},
      {3, 0x10},
      {4, 0x10},
      {5, 0},
      {6, 3},
      {7, 0},
      {8, 0xff},
      // Serial format, analog power, DAC and output driver.
      {9, 0x0c},
      {10, 0x0c},
      {0x0d, 1},
      {0x0e, 2},
      {0x12, 0},
      {0x13, 0x10},
      {0x37, 8},
      {0x32, volume},
  };
  for (const auto &pair : setup)
    ESP_RETURN_ON_ERROR(writeReg(pair[0], pair[1]), tag, "register %02x",
                        pair[0]);
  // Both DAC mute bits can survive an ESP reset while the codec has power.
  uint8_t prev = 0, actual = 0, gain = 0;
  ESP_RETURN_ON_ERROR(readReg(dacControl, prev), tag, "DAC read");
  ESP_RETURN_ON_ERROR(writeReg(dacControl, prev & ~muteBits), tag, "unmute");
  ESP_RETURN_ON_ERROR(readReg(dacControl, actual), tag, "DAC check");
  ESP_RETURN_ON_ERROR(readReg(0x32, gain), tag, "volume check");
  ESP_LOGI(tag, "DAC control 0x%02x -> 0x%02x", prev, actual);
  return (actual & muteBits) || gain != volume ? ESP_ERR_INVALID_STATE : ESP_OK;
}

bool stream(const uint8_t *pcm, size_t count, uint8_t percent = 100) {
  int16_t stereo[frames * 2];
  while (count) {
    size_t n = std::min<size_t>(count, frames);
    for (size_t i = 0; i < n; ++i) {
      int16_t sample = 0;
      if (pcm) {
        memcpy(&sample, pcm, sizeof(sample));
        pcm += sizeof(sample);
        sample = scale_sample(sample, percent);
      }
      stereo[2 * i] = stereo[2 * i + 1] = sample;
    }
    const size_t bytes = n * 2 * sizeof(int16_t);
    size_t sent = 0;
    if (i2s_channel_write(tx, stereo, bytes, &sent, 200) != ESP_OK ||
        sent != bytes)
      return false;
    count -= n;
  }
  return true;
}
} // namespace

bool play_chime(i2c_master_bus_handle_t bus, uint8_t percent) {
  if (!percent)
    return false;
  if (!bus || gpio_set_level(amp, 1) != ESP_OK ||
      gpio_set_direction(amp, GPIO_MODE_OUTPUT) != ESP_OK ||
      initBus(bus) != ESP_OK || i2s_channel_enable(tx) != ESP_OK)
    return false;
  // Warm up the DAC with silence and drain DMA before cutting the amplifier.
  const bool ok = initCodec() == ESP_OK && stream(nullptr, rate / 5) &&
                  gpio_set_level(amp, 0) == ESP_OK &&
                  stream(nullptr, rate / 10) &&
                  stream(pcmStart, (pcmEnd - pcmStart) / 2, percent) &&
                  stream(nullptr, rate / 5);
  const auto off = gpio_set_level(amp, 1);
  const auto stop = i2s_channel_disable(tx);
  return ok && off == ESP_OK && stop == ESP_OK;
}
} // namespace emerald::fw
