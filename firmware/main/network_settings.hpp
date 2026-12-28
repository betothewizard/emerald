#pragma once

#include <algorithm>
#include <cstring>
#include <string_view>

namespace emerald::fw {
struct WifiNetwork {
  char ssid[33]{};
  char password[64]{};
};

// Exact network_v1 blob layout, also used for a single setup submission.
struct NetworkSettings {
  char ssid[33]{};
  char password[64]{};
  char url[161]{};
  char token[129]{};

  bool valid() const {
    return ssid[0] && !ssid[32] && !password[63] && !url[160] && !token[128];
  }
};
static_assert(sizeof(NetworkSettings) == 387);

// network_v2. Pairing belongs to the device, independent of the Wi-Fi in use.
struct NetworkProfiles {
  static constexpr size_t capacity = 5;
  NetworkSettings primary{};
  WifiNetwork others[capacity - 1]{};

  bool valid() const {
    if (!primary.valid())
      return false;
    for (const auto &entry : others)
      if (entry.ssid[32] || entry.password[63])
        return false;
    return true;
  }

  // Prepare in RAM. Only persist this list once the new network gets an IP.
  void promote(const NetworkSettings &candidate) {
    if (primary.ssid[0] && strcmp(primary.ssid, candidate.ssid)) {
      size_t i = 0;
      while (i < capacity - 2 && others[i].ssid[0] &&
             strcmp(others[i].ssid, candidate.ssid))
        ++i;
      for (; i > 0; --i)
        others[i] = others[i - 1];
      memcpy(others[0].ssid, primary.ssid, sizeof(primary.ssid));
      memcpy(others[0].password, primary.password, sizeof(primary.password));
    }
    primary = candidate;
  }

  size_t next(size_t index) const {
    return index < capacity - 1 && others[index].ssid[0] ? index + 1 : 0;
  }
};

inline bool valid_origin(std::string_view url) {
  if (url.substr(0, 7) == "http://")
    url.remove_prefix(7);
  else if (url.substr(0, 8) == "https://")
    url.remove_prefix(8);
  else
    return false;
  const auto colon = url.find(':');
  auto host = url.substr(0, colon);
  if (host.empty() || host.front() == '.' || host.back() == '.' ||
      host.find("..") != host.npos ||
      host.find_first_not_of(
          "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-") !=
          host.npos)
    return false;
  if (colon == url.npos)
    return true;
  auto port = url.substr(colon + 1);
  if (port.empty() || port.size() > 5 ||
      port.find_first_not_of("0123456789") != port.npos)
    return false;
  unsigned value = 0;
  for (char c : port)
    value = 10 * value + c - '0';
  return value > 0 && value <= 65535;
}

// Four single-line inputs, in form order. Do not trim spaces in Wi-Fi
// credentials.
inline const char *parse_settings(std::string_view body, NetworkSettings &out) {
  std::string_view fields[4];
  for (int i = 0; i < 4; ++i) {
    const auto end = body.find('\n');
    if ((end == body.npos) != (i == 3))
      return "Invalid form.";
    fields[i] = body.substr(0, end);
    for (unsigned char c : fields[i])
      if (c < 32 || c == 127)
        return "Invalid character.";
    if (i != 3)
      body.remove_prefix(end + 1);
  }
  auto [ssid, password, url, token] = fields;
  NetworkSettings next = out;
  if (!ssid.empty() || !password.empty() || !next.ssid[0]) {
    if (ssid.empty() || ssid.size() >= sizeof(next.ssid))
      return "Enter a Wi-Fi name of 1 to 32 bytes.";
    if (password.size() < 8 || password.size() >= sizeof(next.password))
      return "Enter a Wi-Fi password of 8 to 63 bytes.";
    std::memset(next.ssid, 0, sizeof(next.ssid));
    std::memset(next.password, 0, sizeof(next.password));
    ssid.copy(next.ssid, ssid.size());
    password.copy(next.password, password.size());
  }
  if (!url.empty() || !token.empty()) {
    if (!url.empty() && url.back() == '/')
      url.remove_suffix(1);
    if (url.size() >= sizeof(next.url) || !valid_origin(url))
      return "Enter a Mac URL with http:// or https:// and no path.";
    if (token.size() < 16 || token.size() >= sizeof(next.token) ||
        token.find(' ') != token.npos)
      return "Enter the companion device token (16 to 128 characters).";
    std::memset(next.url, 0, sizeof(next.url));
    std::memset(next.token, 0, sizeof(next.token));
    url.copy(next.url, url.size());
    token.copy(next.token, token.size());
  }
  out = next;
  return nullptr;
}
} // namespace emerald::fw
