#pragma once
#include "network_settings.hpp"
#include <cstdint>

namespace emerald::fw {
// Called after LVGL and the Wi-Fi driver are ready, before station startup.
// Returns true for new settings that still need to pass a connection test.
bool setup_network(NetworkSettings &settings);
bool load_mac_certificate(const NetworkSettings &settings, char *pem,
                          size_t capacity);
void setup_finish(const NetworkSettings &settings, bool connected);
void setup_check_button(uint32_t now_ms);
} // namespace emerald::fw
