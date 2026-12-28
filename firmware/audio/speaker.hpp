#pragma once
#include "volume.hpp"
#include <driver/i2c_master.h>

namespace emerald::fw {
// One caller at a time, from a worker task. Shares the touch controller bus.
bool play_chime(i2c_master_bus_handle_t bus, uint8_t percent = default_volume);
} // namespace emerald::fw
