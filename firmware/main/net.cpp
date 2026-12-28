#include "net.hpp"
#include "hw.hpp"
#include "setup.hpp"
#include "speaker.hpp"
#include "storage.hpp"
#include "usage_json.hpp"
#include <atomic>
#include <cstdlib>
#include <cstring>
#include <ctime>
#include <esp_crt_bundle.h>
#include <esp_event.h>
#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_netif.h>
#include <esp_sntp.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>
#include <sdkconfig.h>
#include <string>

namespace emerald::fw {
namespace {
constexpr const char *kTag = "emerald_net";
constexpr size_t kMaxResponseBytes = 32 * 1024;
constexpr time_t kMinValidUnixTime = 1700000000;

NetworkProfiles profiles;
const NetworkSettings &settings = profiles.primary;
std::atomic<bool> testing_network{false};
// Only touched by the Wi-Fi event loop after startup.
size_t network_index = 0;
char mac_certificate[1024]{};
SemaphoreHandle_t state_mutex = nullptr;
TaskHandle_t poller_task = nullptr;
std::atomic<bool> wifi_connected{false};
std::atomic<unsigned> disconnects{0};
std::atomic<bool> sntp_started{false};
std::atomic<bool> force_refresh{false};

emerald::DashboardUsage latest_usage;
bool has_update = false;

std::string build_url(const char *path) {
  std::string base(settings.url);
  while (!base.empty() && base.back() == '/')
    base.pop_back();
  return base + path;
}

esp_err_t select_network(size_t index) {
  const char *ssid = index ? profiles.others[index - 1].ssid : settings.ssid;
  const char *password =
      index ? profiles.others[index - 1].password : settings.password;
  wifi_config_t cfg{};
  memcpy(cfg.sta.ssid, ssid, strlen(ssid));
  memcpy(cfg.sta.password, password, strlen(password));
  cfg.sta.threshold.authmode = WIFI_AUTH_WPA2_PSK;
  return esp_wifi_set_config(WIFI_IF_STA, &cfg);
}

void wifi_event_handler(void *, esp_event_base_t base, int32_t id, void *) {
  if (base == WIFI_EVENT && id == WIFI_EVENT_STA_START) {
    esp_wifi_connect();
  } else if (base == WIFI_EVENT && id == WIFI_EVENT_STA_DISCONNECTED) {
    const bool was_connected = wifi_connected.exchange(false);
    ++disconnects;
    // Retry a dropped link once. On a failed join, try the next saved
    // network. Never let a fallback validate a bad password during setup.
    if (!was_connected && !testing_network.load()) {
      const auto next = profiles.next(network_index);
      if (next != network_index && select_network(next) == ESP_OK)
        network_index = next;
    }
    esp_wifi_connect();
  } else if (base == IP_EVENT && id == IP_EVENT_STA_GOT_IP) {
    wifi_connected.store(true);
    if (!sntp_started.exchange(true)) {
      esp_sntp_setoperatingmode(ESP_SNTP_OPMODE_POLL);
      esp_sntp_setservername(0, "pool.ntp.org");
      esp_sntp_setservername(1, "time.google.com");
      esp_sntp_init();
    }
    if (poller_task != nullptr)
      xTaskNotifyGive(poller_task);
  }
}

struct HttpBodySink {
  std::string body;
  bool overflow = false;
};

esp_err_t http_event_handler(esp_http_client_event_t *evt) {
  if (evt->event_id == HTTP_EVENT_ON_DATA && evt->user_data != nullptr &&
      evt->data != nullptr && evt->data_len > 0) {
    auto *sink = static_cast<HttpBodySink *>(evt->user_data);
    if (sink->body.size() + static_cast<size_t>(evt->data_len) >
        kMaxResponseBytes) {
      sink->overflow = true;
      return ESP_FAIL;
    }
    sink->body.append(static_cast<const char *>(evt->data),
                      static_cast<size_t>(evt->data_len));
  }
  return ESP_OK;
}

esp_http_client_handle_t companion_client(const std::string &url,
                                          HttpBodySink &sink, int timeout,
                                          bool post_refresh = false) {

  esp_http_client_config_t cfg = {};
  cfg.url = url.c_str();
  cfg.method = post_refresh ? HTTP_METHOD_POST : HTTP_METHOD_GET;
  cfg.timeout_ms = timeout;
  cfg.disable_auto_redirect = true;
  cfg.event_handler = http_event_handler;
  cfg.user_data = &sink;
  if (mac_certificate[0])
    cfg.cert_pem = mac_certificate;
  else
    cfg.crt_bundle_attach = esp_crt_bundle_attach;

  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (!client)
    return nullptr;

  if (std::strlen(settings.token) > 0) {
    std::string auth = std::string("Bearer ") + settings.token;
    if (esp_http_client_set_header(client, "Authorization", auth.c_str()) !=
        ESP_OK) {
      esp_http_client_cleanup(client);
      return nullptr;
    }
  }

  return client;
}

bool fetch_companion(bool post_refresh, std::string &body_out) {
  HttpBodySink sink;
  auto client =
      companion_client(build_url(post_refresh ? "/v1/refresh" : "/v1/usage"),
                       sink, post_refresh ? 20000 : 5000, post_refresh);
  if (!client)
    return false;
  esp_err_t err = esp_http_client_perform(client);
  int status = esp_http_client_get_status_code(client);
  esp_http_client_cleanup(client);

  if (err != ESP_OK || sink.overflow || status != 200)
    return false;
  body_out = std::move(sink.body);
  return true;
}

// Keep the long poll open during playback and never block LVGL or usage.
void speaker_loop(void *) {
  for (;;) {
    // Coalesce bursts to one pending chime. Ignore work from an old connection.
    uint32_t epoch = 0;
    xTaskNotifyWait(0, UINT32_MAX, &epoch, portMAX_DELAY);
    const auto percent = storage_volume();
    if (wifi_connected && epoch == disconnects.load() &&
        play_chime(hw_i2c_bus(), percent)) {
      ESP_LOGI(kTag, "Chime sent at %u%%", static_cast<unsigned>(percent));
    } else {
      ESP_LOGW(kTag, "Chime skipped");
    }
  }
}

void chime_loop(void *arg) {
  auto speaker = static_cast<TaskHandle_t>(arg);
  const auto url = build_url("/v1/chime");
  for (;;) {
    if (!wifi_connected.load()) {
      vTaskDelay(pdMS_TO_TICKS(1000));
      continue;
    }
    const auto epoch = disconnects.load();
    HttpBodySink sink;
    auto client = companion_client(url, sink, 27000);
    if (client) {
      while (wifi_connected.load() && epoch == disconnects.load()) {
        sink.body.clear();
        if (esp_http_client_perform(client) != ESP_OK || sink.overflow)
          break;
        const auto status = esp_http_client_get_status_code(client);
        if (status == 204)
          continue;
        if (status != 200 || sink.body != "done")
          break;
        if (wifi_connected.load() && epoch == disconnects.load()) {
          xTaskNotify(speaker, epoch, eSetValueWithOverwrite);
        }
      }
      esp_http_client_cleanup(client);
    }
    vTaskDelay(pdMS_TO_TICKS(5000));
  }
}

void start_chimes() {
  TaskHandle_t speaker = nullptr;
  if (xTaskCreate(speaker_loop, "speaker", 5120, nullptr, 4, &speaker) !=
      pdPASS) {
    ESP_LOGW(kTag, "No memory for speaker");
    return;
  }
  if (xTaskCreate(chime_loop, "chime_net", 10240, speaker, 3, nullptr) !=
      pdPASS) {
    vTaskDelete(speaker);
    ESP_LOGW(kTag, "No memory for chime connection");
  }
}

void poller_loop(void *) {
  bool chimes_started = false;
  const TickType_t poll_ticks =
      pdMS_TO_TICKS(CONFIG_EMERALD_POLL_INTERVAL_SEC * 1000);
  for (;;) {
    ulTaskNotifyTake(pdTRUE, poll_ticks);
    const bool do_refresh = force_refresh.exchange(false);

    if (!wifi_connected.load() || std::strlen(settings.url) == 0) {
      if (xSemaphoreTake(state_mutex, pdMS_TO_TICKS(50)) == pdTRUE) {
        latest_usage.live = (std::strlen(settings.url) > 0);
        latest_usage.offline = latest_usage.live;
        latest_usage.reloading = false;
        has_update = true;
        xSemaphoreGive(state_mutex);
      }
      continue;
    }

    std::string body;
    bool ok = fetch_companion(do_refresh, body);
    time_t now = std::time(nullptr);
    int64_t now_unix =
        (now >= kMinValidUnixTime) ? static_cast<int64_t>(now) : 0;

    emerald::DashboardUsage parsed;
    bool parsed_ok = ok && emerald::parse_bundle_json(body, now_unix, parsed);
    if (parsed_ok && !chimes_started && settings.token[0]) {
      start_chimes();
      chimes_started = true;
    }
    static bool live = false;
    if (parsed_ok != live || do_refresh) {
      ESP_LOGI(kTag, "Companion %s", parsed_ok ? "live" : "unavailable");
      live = parsed_ok;
    }

    if (xSemaphoreTake(state_mutex, pdMS_TO_TICKS(100)) == pdTRUE) {
      if (parsed_ok) {
        latest_usage = parsed;
        latest_usage.live = true;
        latest_usage.offline = false;
        latest_usage.reloading = force_refresh.load();
      } else {
        latest_usage.live = true;
        latest_usage.offline = true;
        latest_usage.reloading = force_refresh.load();
      }
      has_update = true;
      xSemaphoreGive(state_mutex);
    }
  }
}
} // namespace

bool net_start() {
  setenv("TZ", CONFIG_EMERALD_TIMEZONE, 1);
  tzset();

  state_mutex = xSemaphoreCreateMutex();

  ESP_ERROR_CHECK(esp_netif_init());
  ESP_ERROR_CHECK(esp_event_loop_create_default());

  wifi_init_config_t cfg = WIFI_INIT_CONFIG_DEFAULT();
  ESP_ERROR_CHECK(esp_wifi_init(&cfg));
  ESP_ERROR_CHECK(esp_wifi_set_storage(WIFI_STORAGE_RAM));
  const auto setup = setup_network(profiles);
  if (!settings.ssid[0]) {
    ESP_ERROR_CHECK(esp_wifi_deinit());
    ESP_LOGI(kTag, "Using offline mode");
    return false;
  }
  esp_netif_create_default_wifi_sta();
  ESP_ERROR_CHECK(esp_event_handler_instance_register(
      WIFI_EVENT, ESP_EVENT_ANY_ID, &wifi_event_handler, nullptr, nullptr));
  ESP_ERROR_CHECK(esp_event_handler_instance_register(
      IP_EVENT, IP_EVENT_STA_GOT_IP, &wifi_event_handler, nullptr, nullptr));

  ESP_ERROR_CHECK(esp_wifi_set_mode(WIFI_MODE_STA));
  testing_network.store(setup == SetupResult::wifi);
  ESP_ERROR_CHECK(select_network(0));
  if (settings.url[0]) {
    if (load_mac_certificate(settings, mac_certificate,
                             sizeof(mac_certificate)))
      ESP_LOGI(kTag, "Using paired Mac over HTTPS and mDNS");
    ESP_ERROR_CHECK(xTaskCreate(poller_loop, "emerald_net", 12288, nullptr, 4,
                                &poller_task) == pdPASS
                        ? ESP_OK
                        : ESP_ERR_NO_MEM);
  }
  ESP_ERROR_CHECK(esp_wifi_start());
  if (setup != SetupResult::unchanged) {
    for (int i = 0; i < 200 && !wifi_connected.load(); ++i)
      vTaskDelay(pdMS_TO_TICKS(100));
    setup_finish(profiles, wifi_connected.load());
    testing_network.store(false);
  }
  return settings.url[0] != 0;
}

void net_trigger_reload() {
  if (!state_mutex || !poller_task)
    return;
  force_refresh.store(true);
  if (xSemaphoreTake(state_mutex, pdMS_TO_TICKS(50)) == pdTRUE) {
    latest_usage.live = true;
    latest_usage.reloading = true;
    has_update = true;
    xSemaphoreGive(state_mutex);
  }
  xTaskNotifyGive(poller_task);
}

bool net_take_usage_update(emerald::DashboardUsage &out) {
  if (!state_mutex)
    return false;
  bool took = false;
  if (xSemaphoreTake(state_mutex, pdMS_TO_TICKS(10)) == pdTRUE) {
    if (has_update) {
      out = latest_usage;
      has_update = false;
      took = true;
    }
    xSemaphoreGive(state_mutex);
  }
  return took;
}

bool net_local_minutes(int &minutes_out) {
  time_t now = std::time(nullptr);
  if (now < kMinValidUnixTime)
    return false;
  std::tm local_tm = {};
  localtime_r(&now, &local_tm);
  minutes_out = local_tm.tm_hour * 60 + local_tm.tm_min;
  return true;
}

} // namespace emerald::fw
