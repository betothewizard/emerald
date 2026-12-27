#pragma once
#include <driver/i2c_master.h>

namespace emerald::fw {
// One caller at a time, from a worker task. Shares the touch controller bus.
bool play_chime(i2c_master_bus_handle_t bus);
} // namespace emerald::fw
