#pragma once

#include <cstdint>

namespace emerald::fw {
void mount_volume_control();
// Called from the display loop. Returns true when a tap belongs to the picker.
bool volume_control(uint32_t now, bool tapped, int x, int y);
} // namespace emerald::fw
