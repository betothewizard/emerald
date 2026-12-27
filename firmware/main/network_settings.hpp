#pragma once

#include <algorithm>
#include <cstring>
#include <string_view>

namespace emerald::fw {
// Persist as a single NVS blob. Change the key when the layout changes.
struct NetworkSettings {
  char ssid[33]{};
  char password[64]{};
  char url[161]{};
  char token[129]{};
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
