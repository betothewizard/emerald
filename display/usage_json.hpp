#pragma once

#include "scene.hpp"
#include <cctype>
#include <cmath>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <string>

namespace emerald {
namespace json_detail {
struct Cursor {
  const std::string &s;
  size_t i = 0;

  void skip_ws() {
    while (i < s.size() &&
           std::isspace(static_cast<unsigned char>(s[i])) != 0) {
      ++i;
    }
  }

  bool consume(char c) {
    skip_ws();
    if (i < s.size() && s[i] == c) {
      ++i;
      return true;
    }
    return false;
  }

  bool parse_string(std::string &out) {
    skip_ws();
    if (i >= s.size() || s[i] != '"')
      return false;
    ++i;
    out.clear();
    while (i < s.size()) {
      char c = s[i++];
      if (c == '"')
        return true;
      if (c == '\\') {
        if (i >= s.size())
          return false;
        char esc = s[i++];
        if (esc == 'u') {
          if (i + 4 > s.size())
            return false;
          i += 4;
          out.push_back('?');
        } else {
          out.push_back(esc);
        }
      } else {
        out.push_back(c);
      }
    }
    return false;
  }

  bool parse_number(double &out) {
    skip_ws();
    if (i >= s.size())
      return false;
    const char *start = s.c_str() + i;
    char *end = nullptr;
    double val = std::strtod(start, &end);
    if (end == start || !std::isfinite(val))
      return false;
    i = static_cast<size_t>(end - s.c_str());
    out = val;
    return true;
  }

  bool consume_literal(const char *lit) {
    skip_ws();
    size_t len = std::strlen(lit);
    if (i + len <= s.size() && s.compare(i, len, lit) == 0) {
      i += len;
      return true;
    }
    return false;
  }

  bool skip_value() {
    skip_ws();
    if (i >= s.size())
      return false;
    char c = s[i];
    if (c == '"') {
      std::string dummy;
      return parse_string(dummy);
    }
    if (c == '{') {
      ++i;
      if (consume('}'))
        return true;
      for (;;) {
        std::string key;
        if (!parse_string(key) || !consume(':') || !skip_value())
          return false;
        if (consume('}'))
          return true;
        if (!consume(','))
          return false;
      }
    }
    if (c == '[') {
      ++i;
      if (consume(']'))
        return true;
      for (;;) {
        if (!skip_value())
          return false;
        if (consume(']'))
          return true;
        if (!consume(','))
          return false;
      }
    }
    if (consume_literal("true") || consume_literal("false") ||
        consume_literal("null"))
      return true;
    double num = 0;
    return parse_number(num);
  }
};

struct RawWindow {
  bool present = false;
  bool has_percent = false;
  double used_percent = 0;
  int64_t resets_at = 0;
};

inline bool parse_window(Cursor &cur, RawWindow &out) {
  cur.skip_ws();
  if (cur.consume_literal("null")) {
    out.present = false;
    return true;
  }
  if (!cur.consume('{'))
    return false;
  out.present = true;
  if (cur.consume('}'))
    return true;
  for (;;) {
    std::string key;
    if (!cur.parse_string(key) || !cur.consume(':'))
      return false;
    if (key == "usedPercent") {
      double v = 0;
      if (!cur.parse_number(v))
        return false;
      out.has_percent = true;
      out.used_percent = v;
    } else if (key == "resetsAt") {
      if (!cur.consume_literal("null")) {
        double v = 0;
        if (!cur.parse_number(v))
          return false;
        out.resets_at = static_cast<int64_t>(v);
      }
    } else {
      if (!cur.skip_value())
        return false;
    }
    if (cur.consume('}'))
      return true;
    if (!cur.consume(','))
      return false;
  }
}

inline WindowView finalize_window(const RawWindow &raw, int64_t observed_at,
                                  int64_t now_unix) {
  if (!raw.present || !raw.has_percent || raw.used_percent < 0.0 ||
      raw.used_percent > 100.0) {
    return {-1};
  }
  if (raw.resets_at > 0 && now_unix >= raw.resets_at &&
      (observed_at <= 0 || observed_at < raw.resets_at)) {
    return {-2};
  }
  WindowView view{static_cast<int>(std::lround(raw.used_percent))};
#ifdef EMERALD_DESKTOP
  view.resets_at = raw.resets_at;
#endif
  return view;
}

inline bool parse_provider(Cursor &cur, int64_t now_unix, ProviderUsage &out) {
  if (!cur.consume('{'))
    return false;
  int version = 0;
  int64_t observed_at = 0;
  std::string source;
  RawWindow primary, secondary;

  if (!cur.consume('}')) {
    for (;;) {
      std::string key;
      if (!cur.parse_string(key) || !cur.consume(':'))
        return false;
      if (key == "version") {
        double v = 0;
        if (!cur.parse_number(v))
          return false;
        version = static_cast<int>(v);
      } else if (key == "observedAt") {
        if (!cur.consume_literal("null")) {
          double v = 0;
          if (!cur.parse_number(v))
            return false;
          observed_at = static_cast<int64_t>(v);
        }
      } else if (key == "source") {
        if (!cur.parse_string(source))
          return false;
      } else if (key == "primary") {
        if (!parse_window(cur, primary))
          return false;
      } else if (key == "secondary") {
        if (!parse_window(cur, secondary))
          return false;
      } else {
        if (!cur.skip_value())
          return false;
      }
      if (cur.consume('}'))
        break;
      if (!cur.consume(','))
        return false;
    }
  }
  if (version != 1)
    return false;
  out.available = (source == "ok");
  out.primary = finalize_window(primary, observed_at, now_unix);
  out.secondary = finalize_window(secondary, observed_at, now_unix);
  return true;
}
} // namespace json_detail

// Parses the allowlisted v1 companion `/v1/usage` JSON bundle into a
// DashboardUsage struct. When `now_unix` is 0 (clock not yet synced via SNTP),
// reset expiry checks are skipped so valid readings stay visible.
inline bool parse_bundle_json(const std::string &body, int64_t now_unix,
                              DashboardUsage &out) {
  json_detail::Cursor cur{body, 0};
  if (!cur.consume('{'))
    return false;
  int version = 0;
  bool has_providers = false;
  DashboardUsage parsed;
  parsed.live = true;

  if (!cur.consume('}')) {
    for (;;) {
      std::string key;
      if (!cur.parse_string(key) || !cur.consume(':'))
        return false;
      if (key == "version") {
        double v = 0;
        if (!cur.parse_number(v))
          return false;
        version = static_cast<int>(v);
      } else if (key == "providers") {
        if (!cur.consume('{'))
          return false;
        has_providers = true;
        if (!cur.consume('}')) {
          for (;;) {
            std::string pname;
            if (!cur.parse_string(pname) || !cur.consume(':'))
              return false;
            if (pname == "codex") {
              if (!json_detail::parse_provider(cur, now_unix, parsed.codex))
                return false;
            } else if (pname == "claude") {
              if (!json_detail::parse_provider(cur, now_unix, parsed.claude))
                return false;
            } else if (pname == "antigravity") {
              if (!json_detail::parse_provider(cur, now_unix,
                                               parsed.antigravity))
                return false;
            } else {
              if (!cur.skip_value())
                return false;
            }
            if (cur.consume('}'))
              break;
            if (!cur.consume(','))
              return false;
          }
        }
      } else {
        if (!cur.skip_value())
          return false;
      }
      if (cur.consume('}'))
        break;
      if (!cur.consume(','))
        return false;
    }
  }
  if (version != 1 || !has_providers)
    return false;
  out = parsed;
  return true;
}

// Validates a saved pet name (1..16 printable ASCII letters, digits, spaces,
// hyphens, or underscores, and not all spaces). Shared between simulator and
// ESP32-S3 NVS storage.
inline bool valid_pet_name(const std::string &name) {
  return !name.empty() && name.size() <= 16 &&
         name.find_first_not_of("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRST"
                                "UVWXYZ0123456789 _-") == std::string::npos &&
         name.find_first_not_of(' ') != std::string::npos;
}
} // namespace emerald
