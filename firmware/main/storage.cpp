#include "storage.hpp"
#include "defaults.hpp"
#include "usage_json.hpp"
#include <esp_log.h>
#include <nvs.h>
#include <nvs_flash.h>

namespace emerald::fw {
namespace {
constexpr const char *kTag = "emerald_nvs";
constexpr const char *kNamespace = "emerald";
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
