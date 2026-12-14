#pragma once

#include "scene.hpp"

namespace emerald::fw {

// Starts Wi-Fi STA (if configured), SNTP clock sync, and the background
// companion polling FreeRTOS task. Safe to call with empty Wi-Fi/companion
// settings (runs standalone offline).
void net_start();

// Requests an immediate POST /v1/refresh from the companion on the background
// task (triggered when the user taps the Reload button).
void net_trigger_reload();

// Copies the newest DashboardUsage snapshot if updated since the last call.
bool net_take_usage_update(emerald::DashboardUsage &out);

// Returns true and writes minutes since local midnight (0..1439) once SNTP
// has synced a valid clock.
bool net_local_minutes(int &minutes_out);

} // namespace emerald::fw
