#include "setup.hpp"
#include "hw.hpp"
#include "pins.hpp"
#include <atomic>
#include <bootloader_random.h>
#include <cstdio>
#include <esp_attr.h>
#include <esp_http_server.h>
#include <esp_log.h>
#include <esp_random.h>
#include <esp_system.h>
#include <esp_timer.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <lvgl.h>
#include <nvs.h>
#include <string>

namespace emerald::fw {
namespace {
#ifdef EMERALD_PAIR_MAC
#include "../build/pair_mac.hpp"
#endif

constexpr char tag[] = "emerald_setup";
constexpr char key[] = "network_v2";
constexpr char page_url[] = "http://192.168.4.1";
constexpr uint32_t enter_setup = 0x45534D01, retry_setup = 0x45534D02;
RTC_NOINIT_ATTR uint32_t next_boot;
extern const char html[] asm("_binary_setup_html_start");

struct Portal {
  NetworkSettings candidate;
  std::atomic<bool> submitted{false};
};

bool load(NetworkProfiles &profiles) {
  nvs_handle_t handle;
  if (nvs_open("emerald", NVS_READONLY, &handle) != ESP_OK)
    return false;
  size_t size = sizeof(profiles);
  auto err = nvs_get_blob(handle, key, &profiles, &size);
  bool ok = err == ESP_OK && size == sizeof(profiles) && profiles.valid();
  if (err == ESP_ERR_NVS_NOT_FOUND) {
    // Read legacy settings in place. A normal boot never rewrites flash.
    size = sizeof(profiles.primary);
    ok = nvs_get_blob(handle, "network_v1", &profiles.primary, &size) ==
             ESP_OK &&
         size == sizeof(profiles.primary) && profiles.primary.valid();
  }
  nvs_close(handle);
  return ok;
}

bool save(const NetworkProfiles &profiles) {
  nvs_handle_t handle;
  if (nvs_open("emerald", NVS_READWRITE, &handle) != ESP_OK)
    return false;
  bool ok = nvs_set_blob(handle, key, &profiles, sizeof(profiles)) == ESP_OK &&
            nvs_commit(handle) == ESP_OK;
  nvs_close(handle);
  return ok;
}

esp_err_t page(httpd_req_t *r) {
  auto &portal = *static_cast<Portal *>(r->user_ctx);
  httpd_resp_set_hdr(r, "Cache-Control", "no-store");
  if (!portal.submitted.load() && portal.candidate.ssid[0] &&
      !strchr(r->uri, '?')) {
    httpd_resp_set_status(r, "302 Found");
    httpd_resp_set_hdr(r, "Location", "/?saved");
    return httpd_resp_sendstr(r, "");
  }
  httpd_resp_set_hdr(r, "X-Frame-Options", "DENY");
  httpd_resp_set_hdr(r, "Referrer-Policy", "no-referrer");
  return httpd_resp_sendstr(r, html);
}

bool setup_request(httpd_req_t *r) {
  auto &portal = *static_cast<Portal *>(r->user_ctx);
  char host[32], header[4];
  // Cross-origin forms cannot set this header. No CORS or OPTIONS handler.
  return !portal.submitted.load() &&
         httpd_req_get_hdr_value_str(r, "Host", host, sizeof(host)) == ESP_OK &&
         !strcmp(host, "192.168.4.1") &&
         httpd_req_get_hdr_value_str(r, "X-Emerald-Setup", header,
                                     sizeof(header)) == ESP_OK &&
         !strcmp(header, "1");
}

esp_err_t scan(httpd_req_t *r) {
  if (!setup_request(r) || r->content_len)
    return httpd_resp_send_err(r, HTTPD_400_BAD_REQUEST, "Invalid request.");

  // One setup client. Block the HTTP task only, keeping touch and QR live.
  httpd_resp_set_hdr(r, "Cache-Control", "no-store");
  if (esp_wifi_scan_start(nullptr, true) != ESP_OK) {
    esp_wifi_clear_ap_list();
    return httpd_resp_send_err(r, HTTPD_500_INTERNAL_SERVER_ERROR,
                               "Scan failed.");
  }
  // Send only signal strength and visible, compatible names. No saved
  // credentials or BSSIDs. Let the phone sort and deduplicate access points.
  std::string list;
  wifi_ap_record_t ap{};
  while (esp_wifi_scan_get_ap_record(&ap) == ESP_OK) {
    if (ap.authmode != WIFI_AUTH_WPA2_PSK &&
        ap.authmode != WIFI_AUTH_WPA_WPA2_PSK &&
        ap.authmode != WIFI_AUTH_WPA2_WPA3_PSK)
      continue;
    const char *name = reinterpret_cast<const char *>(ap.ssid);
    std::string_view ssid(name, strnlen(name, sizeof(ap.ssid)));
    if (ssid.empty() || ssid.size() > 32 ||
        std::any_of(ssid.begin(), ssid.end(),
                    [](unsigned char c) { return c < 32 || c == 127; }))
      continue;
    list += std::to_string(ap.rssi);
    list += '\t';
    list.append(ssid);
    list += '\n';
    if (list.size() >= 4096)
      break;
  }
  esp_wifi_clear_ap_list();
  httpd_resp_set_type(r, "text/plain; charset=utf-8");
  return httpd_resp_send(r, list.data(), list.size());
}

esp_err_t submit(httpd_req_t *r) {
  auto &portal = *static_cast<Portal *>(r->user_ctx);
  if (!setup_request(r) || r->content_len > 512)
    return httpd_resp_send_err(r, HTTPD_400_BAD_REQUEST, "Invalid request.");
  std::string body(r->content_len, '\0');
  for (size_t i = 0; i < body.size();) {
    int n = httpd_req_recv(r, body.data() + i, body.size() - i);
    if (n <= 0)
      return ESP_FAIL;
    i += n;
  }
  if (auto error = parse_settings(body, portal.candidate))
    return httpd_resp_send_err(r, HTTPD_400_BAD_REQUEST, error);
  httpd_resp_set_type(r, "text/plain");
  auto result = httpd_resp_sendstr(r, "Check emerald for the result. Your "
                                      "phone can rejoin your usual network.");
  portal.submitted.store(true);
  return result;
}

void label(const char *text, int x, int y, uint32_t color,
           const lv_font_t *font = &lv_font_montserrat_14) {
  auto *line = lv_label_create(lv_screen_active());
  lv_obj_set_style_text_font(line, font, 0);
  lv_obj_set_style_text_color(line, lv_color_hex(color), 0);
  lv_label_set_text(line, text);
  lv_obj_set_pos(line, x, y);
}

void instructions(const char *ssid, const char *pass, bool joined, bool saved,
                  bool retry) {
  auto *screen = lv_screen_active();
  lv_obj_clean(screen);
  lv_obj_set_style_bg_color(screen, lv_color_hex(0x111823), 0);
  lv_obj_remove_flag(screen, LV_OBJ_FLAG_SCROLLABLE);
  label("emerald", 12, 10, 0x86efc1, &lv_font_montserrat_16);
  label(retry ? "Try again" : "Wi-Fi setup", 215, 12,
        retry ? 0xffc394 : 0xcbd5e1);
#if LV_USE_QRCODE
  std::string data =
      joined ? std::string(page_url) + (saved ? "/?saved" : "/")
             : std::string("WIFI:T:WPA;S:") + ssid + ";P:" + pass + ";;";
  auto *qr = lv_qrcode_create(screen);
  lv_qrcode_set_size(qr, 120);
  lv_obj_set_style_outline_color(qr, lv_color_white(), 0);
  lv_obj_set_style_outline_width(qr, 12, 0);
  lv_obj_set_style_outline_pad(qr, 0, 0);
  lv_obj_set_pos(qr, 20, 58);
  lv_qrcode_update(qr, data.c_str(), data.size());
#endif
  label(joined ? "2 / Open setup" : "1 / Join Wi-Fi", 164, 53, 0xffffff,
        &lv_font_montserrat_16);
  label(joined ? "Scan or open" : "Scan or join", 164, 84, 0xb3bfcc);
  label(joined ? "http://192.168.4.1" : ssid, 164, 106, 0x86efc1);
  label(joined ? "in your browser" : "Password", 164, 139, 0xb3bfcc);
  if (!joined)
    label(pass, 164, 161, 0xffffff, &lv_font_montserrat_16);
  label(saved ? "Tap here to cancel" : "Tap here to skip", 12, 207, 0x86efc1);
  label("10 min limit", 220, 208, 0xb3bfcc, &lv_font_montserrat_12);
  lv_refr_now(nullptr);
}

void message(const char *title, const char *detail) {
  lv_obj_clean(lv_screen_active());
  label(title, 18, 85, 0x86efc1, &lv_font_montserrat_16);
  label(detail, 18, 120, 0xffffff);
  lv_refr_now(nullptr);
}
} // namespace

bool load_mac_certificate(const NetworkSettings &settings, char *pem,
                          size_t capacity) {
  nvs_handle_t handle;
  if (nvs_open("emerald", NVS_READONLY, &handle) != ESP_OK)
    return false;
  char origin[sizeof(settings.url)]{};
  size_t len = sizeof(origin);
  const bool matched =
      nvs_get_str(handle, "mac_url", origin, &len) == ESP_OK &&
      !strcmp(origin, settings.url) &&
      nvs_get_str(handle, "mac_cert", pem, &capacity) == ESP_OK;
  nvs_close(handle);
  return matched;
}

SetupResult setup_network(NetworkProfiles &profiles) {
  bool saved = load(profiles);
  if (!saved)
    profiles = {};
  auto &settings = profiles.primary;
#ifdef EMERALD_PAIR_MAC
  // Only migrate a pre-existing pairing when its origin matches exactly.
  if (saved && settings.token[0] && !strcmp(settings.url, previous_origin)) {
    static_assert(sizeof(mac_origin) <= sizeof(settings.url));
    static_assert(sizeof(public_certificate) <= 1024);
    nvs_handle_t handle;
    ESP_ERROR_CHECK(nvs_open("emerald", NVS_READWRITE, &handle));
    ESP_ERROR_CHECK(nvs_set_str(handle, "mac_cert", public_certificate));
    ESP_ERROR_CHECK(nvs_set_str(handle, "mac_url", mac_origin));
    ESP_ERROR_CHECK(nvs_commit(handle));
    nvs_close(handle);
    strcpy(settings.url, mac_origin);
    if (!save(profiles)) {
      ESP_LOGE(tag, "Could not save the new companion URL");
    } else {
      ESP_LOGI(tag, "Saved mDNS companion URL");
    }
  }
#endif
  const uint32_t reason = esp_reset_reason() == ESP_RST_SW ? next_boot : 0;
  next_boot = 0;
  if (saved && reason != enter_setup && reason != retry_setup)
    return SetupResult::unchanged;

  auto *netif = esp_netif_create_default_wifi_ap();
  ESP_ERROR_CHECK(esp_wifi_set_mode(WIFI_MODE_APSTA));
  wifi_config_t ap{};
  uint8_t mac[6];
  ESP_ERROR_CHECK(esp_wifi_get_mac(WIFI_IF_AP, mac));
  auto *ssid = reinterpret_cast<char *>(ap.ap.ssid);
  auto *pass = reinterpret_cast<char *>(ap.ap.password);
  snprintf(ssid, sizeof(ap.ap.ssid), "emerald-%02X%02X", mac[4], mac[5]);
  constexpr char alphabet[] = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
  // Seed from the hardware entropy source before starting the radio.
  bootloader_random_enable();
  for (int i = 0; i < 12; ++i)
    pass[i] = alphabet[esp_random() & 31];
  bootloader_random_disable();
  ap.ap.authmode = WIFI_AUTH_WPA2_PSK;
  ap.ap.max_connection = 1;
  ESP_ERROR_CHECK(esp_wifi_set_config(WIFI_IF_AP, &ap));
  ESP_ERROR_CHECK(esp_wifi_start());

  Portal portal{settings};
  httpd_handle_t server = nullptr;
  httpd_config_t cfg = HTTPD_DEFAULT_CONFIG();
  cfg.stack_size = 6144;
  cfg.lru_purge_enable = true;
  cfg.recv_wait_timeout = 3;
  ESP_ERROR_CHECK(httpd_start(&server, &cfg));
  httpd_uri_t route{};
  route.uri = "/";
  route.method = HTTP_GET;
  route.handler = page;
  route.user_ctx = &portal;
  ESP_ERROR_CHECK(httpd_register_uri_handler(server, &route));
  route.uri = "/scan";
  route.method = HTTP_POST;
  route.handler = scan;
  ESP_ERROR_CHECK(httpd_register_uri_handler(server, &route));
  route.uri = "/save";
  route.handler = submit;
  ESP_ERROR_CHECK(httpd_register_uri_handler(server, &route));
  bool joined = false;
  instructions(ssid, pass, joined, saved, reason == retry_setup);
  ESP_LOGI(tag, "Setup ready on private AP");
  const int64_t deadline = esp_timer_get_time() + 600000000LL;
  while (!portal.submitted.load() && esp_timer_get_time() < deadline) {
    wifi_sta_list_t clients{};
    if (esp_wifi_ap_get_sta_list(&clients) == ESP_OK &&
        joined != (clients.num > 0)) {
      joined = clients.num > 0;
      instructions(ssid, pass, joined, saved, false);
    }
    int x, y;
    if (hw_read_touch(x, y) && y >= 194 && x < 190)
      break;
    lv_timer_handler();
    vTaskDelay(pdMS_TO_TICKS(100));
  }
  if (portal.submitted.load())
    vTaskDelay(pdMS_TO_TICKS(800));
  ESP_ERROR_CHECK(httpd_stop(server));
  ESP_ERROR_CHECK(esp_wifi_stop());
  esp_netif_destroy_default_wifi(netif);
  lv_obj_clean(lv_screen_active());
  if (!portal.submitted.load())
    return SetupResult::unchanged;
  const auto change =
      !strcmp(portal.candidate.ssid, settings.ssid) &&
              !strcmp(portal.candidate.password, settings.password)
          ? SetupResult::pairing_only
          : SetupResult::wifi;
  profiles.promote(portal.candidate);
  message("Connecting...", "Checking Wi-Fi before saving.");
  return change;
}

void setup_finish(const NetworkProfiles &profiles, bool connected) {
  bool ok = connected && save(profiles);
  if (ok) {
    message("Wi-Fi connected", profiles.primary.url[0]
                                   ? "Syncing usage..."
                                   : "Saved. No Mac paired yet.");
  } else {
    message(connected ? "Could not save" : "Could not join Wi-Fi",
            "Settings unchanged. Restarting setup.");
  }
  vTaskDelay(pdMS_TO_TICKS(1800));
  if (!ok) {
    next_boot = retry_setup;
    esp_restart();
  }
  lv_obj_clean(lv_screen_active());
}

void setup_check_button(uint32_t now_ms) {
  static uint32_t pressed_at = 0;
  if (gpio_get_level(pins::kBootButton) == 0) {
    if (!pressed_at)
      pressed_at = now_ms;
  } else {
    if (pressed_at && now_ms - pressed_at >= 3000) {
      next_boot = enter_setup;
      esp_restart();
    }
    pressed_at = 0;
  }
}
} // namespace emerald::fw
