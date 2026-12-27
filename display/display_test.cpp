#include "defaults.hpp"
#include "pet_sprite.hpp"
#include "usage_json.hpp"

int main() {
  static_assert(emerald::width == 320 && emerald::height == 240);
  static_assert(emerald::default_pet_name == "emerald");

  if (!emerald::valid_pet_name("emerald") ||
      !emerald::valid_pet_name("moss-1") || emerald::valid_pet_name("   ") ||
      emerald::valid_pet_name("abcdefghijklmnopq")) {
    return 1;
  }

  // The default touch build only stores percentages after checking expiry.
  static_assert(sizeof(emerald::WindowView) == sizeof(int));
  static_assert(emerald::WindowView{0}.remaining_percent() == 100);
  static_assert(emerald::WindowView{15}.remaining_percent() == 85);
  static_assert(emerald::WindowView{100}.remaining_percent() == 0);
  static_assert(emerald::WindowView{-1}.remaining_percent() == -1);
  static_assert(emerald::WindowView{-2}.remaining_percent() == -2);
  emerald::DashboardUsage u;
  const std::string payload =
      R"({"version":1,"providers":{)"
      R"("codex":{"version":1,"observedAt":1800000000,"source":"ok","primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1800001000},"secondary":null},)"
      R"("claude":{"version":1,"observedAt":1800000000,"source":"ok","primary":{"usedPercent":40,"windowDurationMins":300,"resetsAt":1800000500},"secondary":{"usedPercent":59.8,"windowDurationMins":10080,"resetsAt":1800500000}},)"
      R"("antigravity":{"version":1,"observedAt":null,"source":"unavailable","primary":null,"secondary":null}}})";

  // With valid clock past Claude primary reset: primary -> -2 (awaiting data).
  if (!emerald::parse_bundle_json(payload, 1800000600, u))
    return 1;
  if (!u.codex.available || u.codex.primary.used_percent != 0 ||
      u.codex.secondary.used_percent != -1)
    return 1;
  if (!u.claude.available || u.claude.primary.used_percent != -2 ||
      u.claude.secondary.used_percent != 60)
    return 1;
  if (u.antigravity.available || u.antigravity.primary.used_percent != -1)
    return 1;

  // Without synced clock (now_unix == 0), reset expiry is skipped so 40% stays
  // visible.
  if (!emerald::parse_bundle_json(payload, 0, u))
    return 1;
  if (u.claude.primary.used_percent != 40)
    return 1;

  // Unsupported schema version is rejected.
  if (emerald::parse_bundle_json(R"({"version":2,"providers":{}})", 1800000600,
                                 u))
    return 1;

  // Verify shared 32x32 pet sprite poses & palette mapping.
  const auto idle = emerald::compose_pet_sprite();
  const auto blink = emerald::compose_pet_sprite({true, 0, false});
  const auto glance = emerald::compose_pet_sprite({false, 1, false});
  const auto happy = emerald::compose_pet_sprite({false, 0, true});
  if (idle == blink || idle == glance || idle == happy)
    return 1;
  uint32_t rgb = 0;
  if (emerald::pet_palette_rgb('.', rgb))
    return 1;
  if (!emerald::pet_palette_rgb('B', rgb) || rgb != 0x1ed494)
    return 1;

  return 0;
}
