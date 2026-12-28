#pragma once
#include "network_settings.hpp"
#include <cstdint>

namespace emerald::fw {
// Called after LVGL and the Wi-Fi driver are ready, before station startup.
enum class SetupResult { unchanged, wifi, pairing_only };
SetupResult setup_network(NetworkProfiles &profiles);
bool load_mac_certificate(const NetworkSettings &settings, char *pem,
                          size_t capacity);
void setup_finish(const NetworkProfiles &profiles, bool connected);
void setup_check_button(uint32_t now_ms);
} // namespace emerald::fw
