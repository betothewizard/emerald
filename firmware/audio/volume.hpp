#pragma once

#include <algorithm>
#include <cstdint>

namespace emerald::fw {
constexpr uint8_t default_volume = 5;
constexpr uint8_t volume_levels[] = {0, 5, 25, 50, 75, 100};

constexpr bool valid_volume(uint8_t percent) {
  for (auto level : volume_levels)
    if (percent == level)
      return true;
  return false;
}
static_assert(valid_volume(default_volume) && !valid_volume(10));

// Linear PCM gain. 100% is the original recording at the original DAC gain.
constexpr int16_t scale_sample(int16_t sample, uint8_t percent) {
  return static_cast<int16_t>(static_cast<int32_t>(sample) *
                              std::min<int>(percent, 100) / 100);
}
static_assert(scale_sample(-32768, 5) == -1638);
static_assert(scale_sample(32767, 5) == 1638);
static_assert(scale_sample(-32768, 25) == -8192);
static_assert(scale_sample(32767, 25) == 8191);
static_assert(scale_sample(32767, 0) == 0);
static_assert(scale_sample(32767, 100) == 32767);
} // namespace emerald::fw
