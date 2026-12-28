#pragma once

#include <cstdint>
#include <string>

namespace emerald::fw {

// Initializes NVS flash storage (formatting cleanly if NVS version changed).
void storage_init();
uint8_t storage_volume();
bool storage_save_volume(uint8_t percent);

// Loads the saved pet name from NVS, falling back to emerald::default_pet_name.
std::string storage_load_pet_name();

// Validates and persists a pet name in NVS.
bool storage_save_pet_name(const std::string &name);

} // namespace emerald::fw
