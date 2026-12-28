#include "storage.hpp"
#include "defaults.hpp"
#include "usage_json.hpp"
#include "volume.hpp"
#include <atomic>
#include <esp_log.h>
#include <nvs.h>
#include <nvs_flash.h>

namespace emerald::fw {
namespace {
constexpr const char *kTag = "emerald_nvs";
constexpr const char *kNamespace = "emerald";
constexpr char kVolumeKey[] = "chime_volume";
std::atomic<uint8_t> volume{default_volume};
constexpr const char *kPetNameKey = "pet_name";
} // namespace

void storage_init() {
  esp_err_t err = nvs_flash_init();
  if (err == ESP_ERR_NVS_NO_FREE_PAGES ||
      err == ESP_ERR_NVS_NEW_VERSION_FOUND) {
    ESP_ERROR_CHECK(nvs_flash_erase());
    err = nvs_flash_init();
  }
  ESP_ERROR_CHECK(err);
  nvs_handle_t handle;
  if (nvs_open(kNamespace, NVS_READONLY, &handle) == ESP_OK) {
    uint8_t saved;
    if (nvs_get_u8(handle, kVolumeKey, &saved) == ESP_OK && valid_volume(saved))
      volume.store(saved);
    nvs_close(handle);
  }
}

uint8_t storage_volume() { return volume.load(); }

bool storage_save_volume(uint8_t percent) {
  if (!valid_volume(percent))
    return false;
  if (percent == volume.load())
    return true;
  nvs_handle_t handle;
  if (nvs_open(kNamespace, NVS_READWRITE, &handle) != ESP_OK)
    return false;
  const bool saved = nvs_set_u8(handle, kVolumeKey, percent) == ESP_OK &&
                     nvs_commit(handle) == ESP_OK;
  nvs_close(handle);
  if (saved)
    volume.store(percent);
  return saved;
}

std::string storage_load_pet_name() {
  nvs_handle_t handle = 0;
  if (nvs_open(kNamespace, NVS_READONLY, &handle) != ESP_OK) {
    return std::string(emerald::default_pet_name);
  }
  char buf[24] = {};
  size_t len = sizeof(buf);
  esp_err_t err = nvs_get_str(handle, kPetNameKey, buf, &len);
  nvs_close(handle);
  if (err == ESP_OK) {
    std::string candidate(buf);
    if (emerald::valid_pet_name(candidate))
      return candidate;
  }
  return std::string(emerald::default_pet_name);
}

bool storage_save_pet_name(const std::string &name) {
  if (!emerald::valid_pet_name(name))
    return false;
  nvs_handle_t handle = 0;
  if (nvs_open(kNamespace, NVS_READWRITE, &handle) != ESP_OK) {
    ESP_LOGW(kTag, "Failed to open NVS namespace for writing");
    return false;
  }
  esp_err_t err = nvs_set_str(handle, kPetNameKey, name.c_str());
  if (err == ESP_OK)
    err = nvs_commit(handle);
  nvs_close(handle);
  return err == ESP_OK;
}

} // namespace emerald::fw
