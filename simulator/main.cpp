#include "defaults.hpp"
#include "scene.hpp"
#include "usage_client.h"
#include <SDL.h>
#include <array>
#include <chrono>
#include <condition_variable>
#include <cstdio>
#include <cstdlib>
#include <ctime>
#include <fstream>
#include <lvgl.h>
#include <memory>
#include <mutex>
#include <string>
#include <thread>

namespace {
using namespace emerald;
using Frame = std::array<uint16_t, width * height>;
alignas(4) Frame frame;
bool dirty = false;

void flush(lv_display_t *display, const lv_area_t *, uint8_t *) {
  dirty = true;
  lv_display_flush_ready(display);
}

void render(SDL_Window *window, uint32_t ms) {
  tick(ms);
  lv_refr_now(nullptr);
  if (!dirty)
    return;
  auto *image = SDL_CreateRGBSurfaceWithFormatFrom(
      frame.data(), width, height, 16, width * 2, SDL_PIXELFORMAT_RGB565);
  auto *surface = SDL_GetWindowSurface(window);
  if (!image || !surface ||
      SDL_BlitScaled(image, nullptr, surface, nullptr) < 0 ||
      SDL_UpdateWindowSurface(window) < 0) {
    std::fprintf(stderr, "display: %s\n", SDL_GetError());
    std::exit(1);
  }
  SDL_FreeSurface(image);
  dirty = false;
}

bool valid(const std::string &name) {
  return !name.empty() && name.size() <= 16 &&
         name.find_first_not_of("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRST"
                                "UVWXYZ0123456789 _-") == std::string::npos &&
         name.find_first_not_of(' ') != std::string::npos;
}

std::string load_name(const std::string &path) {
  std::string name;
  std::getline(std::ifstream(path), name);
  return valid(name) ? name : std::string(default_pet_name);
}

DashboardUsage demo_usage() {
  DashboardUsage u;
  u.codex = {{35}, {60}, true};
  u.claude = {{72}, {24}, true};
  u.antigravity = {{48}, {16}, true};
  u.live = false;
  return u;
}

int local_minutes_now() {
  std::time_t t = std::time(nullptr);
  std::tm tm_local{};
  localtime_r(&t, &tm_local);
  return tm_local.tm_hour * 60 + tm_local.tm_min;
}

struct SkyPreset {
  const char *label;
  int minutes; // -1 = live local clock
};

constexpr SkyPreset kSkyPresets[] = {
    {nullptr, -1},
    {"dawn (06:15)", 6 * 60 + 15},
    {"day (12:30)", 12 * 60 + 30},
    {"sunset (18:15)", 18 * 60 + 15},
    {"night (01:00)", 1 * 60},
};

std::string window_title(bool editing, int sky_index) {
  if (editing)
    return "name your pet  /  enter to save  /  esc to cancel";
  if (sky_index > 0)
    return std::string("emerald  /  sky: ") + kSkyPresets[sky_index].label +
           "  /  T cycle sky";
  return "emerald  /  1-3 zoom  /  N rename  /  R reload  /  T sky";
}

struct LivePoller {
  std::string host;
  int port = 8787;
  bool enabled = false;

  std::mutex mu;
  std::condition_variable cv;
  bool stop = false;
  bool force_refresh = false;
  bool has_update = false;
  DashboardUsage latest;
  std::thread worker;

  void start(const std::string &addr) {
    if (!sim::parse_host_port(addr, host, port))
      return;
    enabled = true;
    latest.live = true;
    latest.reloading = true;
    worker = std::thread([this] { loop(); });
  }

  void trigger_reload() {
    if (!enabled)
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      force_refresh = true;
      latest.reloading = true;
      has_update = true;
    }
    cv.notify_one();
  }

  bool take_update(DashboardUsage &out) {
    std::lock_guard<std::mutex> lock(mu);
    if (!has_update)
      return false;
    out = latest;
    has_update = false;
    return true;
  }

  void shutdown() {
    if (!enabled)
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      stop = true;
    }
    cv.notify_one();
    if (worker.joinable())
      worker.join();
    enabled = false;
  }

  ~LivePoller() { shutdown(); }

private:
  void loop() {
    bool first = true;
    int warmup_polls = 0;
    for (;;) {
      bool do_refresh = false;
      {
        std::unique_lock<std::mutex> lock(mu);
        if (!first && !force_refresh && !stop) {
          auto wait_time = (warmup_polls > 0 && warmup_polls < 15)
                               ? std::chrono::seconds(1)
                               : std::chrono::seconds(5);
          cv.wait_for(lock, wait_time,
                      [this] { return stop || force_refresh; });
        }
        if (stop)
          return;
        do_refresh = force_refresh;
        force_refresh = false;
        first = false;
      }

      std::string body;
      bool ok = false;
      if (do_refresh) {
        ok = sim::http_request_loopback(host, port, "POST", "/v1/refresh", 20,
                                        body);
      } else {
        ok =
            sim::http_request_loopback(host, port, "GET", "/v1/usage", 5, body);
      }

      DashboardUsage parsed;
      int64_t now_unix = static_cast<int64_t>(std::time(nullptr));
      bool parsed_ok = ok && sim::parse_bundle_json(body, now_unix, parsed);

      const bool all_empty = parsed_ok && !parsed.codex.available &&
                             !parsed.claude.available &&
                             !parsed.antigravity.available &&
                             parsed.codex.primary.used_percent == -1 &&
                             parsed.claude.primary.used_percent == -1 &&
                             parsed.antigravity.primary.used_percent == -1;

      std::lock_guard<std::mutex> lock(mu);
      if (parsed_ok) {
        latest = parsed;
        latest.live = true;
        latest.offline = false;
        if (all_empty && warmup_polls < 15) {
          warmup_polls++;
          latest.reloading = true;
        } else {
          warmup_polls = 15;
          latest.reloading = force_refresh;
        }
      } else {
        latest.live = true;
        latest.offline = true;
        latest.reloading = force_refresh;
      }
      has_update = true;
    }
  }
};

struct Options {
  bool test = false;
  bool demo = false;
  std::string companion = "127.0.0.1:8787";
};

int interact(SDL_Window *window, const std::string &path, const Options &opts);

int run_self_tests(SDL_Window *window) {
  // Capture the expected idle frame at the end of the reaction.
  render(window, 1900);
  Frame initial = frame;
  render(window, 1000);
  Frame idle = frame;
  if (initial == idle)
    return 1;
  if (hover(16, 14, 1000) != Action::Rename ||
      click(16, 14, 1000) != Action::Rename ||
      tap(16, 14, 1000) != Action::None ||
      hover(200, 14, 1000) != Action::None ||
      hover(300, 14, 1000) != Action::Reload)
    return 1;
  for (int y : {181, 202, 223}) {
    for (int x : {110, 250}) {
      if (hover(x, y, 1000) != Action::None)
        return 1;
      render(window, 1000);
      if (frame == idle)
        return 1;
    }
  }
  if (hover(130, 120, 1000) != Action::Pet)
    return 1;
  render(window, 1000);
  Frame left = frame;
  hover(190, 120, 1000);
  render(window, 1000);
  if (frame == left || frame == idle)
    return 1;
  render(window, 3300);
  Frame resting = frame;
  hover(130, 120, 3300);
  render(window, 3300);
  if (frame != resting || click(100, 60, 3300) != Action::None)
    return 1;
  hover(-1, -1, 3300);
  if (tap(0, 0, 1000) != Action::None)
    return 1;
  render(window, 1000);
  if (frame != idle)
    return 1;
  if (tap(160, 120, 1000) != Action::Pet)
    return 1;
  render(window, 1000);
  if (frame == idle)
    return 1;
  render(window, 1900);
  if (frame != initial)
    return 1;

  // Reload button tap must return Action::Reload and highlight.
  if (tap(300, 14, 1900) != Action::Reload)
    return 1;
  render(window, 1900);
  if (frame == initial)
    return 1;

  // Verify live bundle JSON parsing: real zero, passed reset -> -2, missing ->
  // -1, and unsupported version rejection.
  DashboardUsage parsed;
  const std::string fixture =
      R"({"version":1,"providers":{)"
      R"("codex":{"version":1,"observedAt":1800000000,"source":"ok","primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1800001000},"secondary":null},)"
      R"("claude":{"version":1,"observedAt":1800000000,"source":"ok","primary":{"usedPercent":40,"windowDurationMins":300,"resetsAt":1800000500},"secondary":{"usedPercent":59.8,"windowDurationMins":10080,"resetsAt":1800500000}},)"
      R"("antigravity":{"version":1,"observedAt":null,"source":"unavailable","primary":null,"secondary":null}}})";
  if (!sim::parse_bundle_json(fixture, 1800000600, parsed))
    return 1;
  if (!parsed.codex.available || parsed.codex.primary.used_percent != 0 ||
      parsed.codex.primary.resets_at != 1800001000 ||
      parsed.codex.secondary.used_percent != -1)
    return 1;
  if (!parsed.claude.available || parsed.claude.primary.used_percent != -2 ||
      parsed.claude.secondary.used_percent != 60)
    return 1;
  if (parsed.antigravity.available ||
      parsed.antigravity.primary.used_percent != -1)
    return 1;
  if (sim::parse_bundle_json(R"({"version":2,"providers":{}})", 1800000600,
                             parsed))
    return 1;

  update_usage(parsed);
  render(window, 2500);

  // Verify dynamic time-of-day sky changes across sunset, day, night, and wraps
  // out-of-range inputs safely.
  set_local_minutes(18 * 60 + 15);
  render(window, 2500);
  Frame sunset_frame = frame;
  set_local_minutes(12 * 60 + 30);
  render(window, 2500);
  Frame day_frame = frame;
  set_local_minutes(1 * 60);
  render(window, 2500);
  Frame night_frame = frame;
  if (sunset_frame == day_frame || day_frame == night_frame ||
      sunset_frame == night_frame)
    return 1;
  set_local_minutes(-60); // 23:00 (night)
  set_local_minutes(1440 + 12 * 60 + 30);
  render(window, 2500);
  if (frame != day_frame)
    return 1;

  if (valid("   ") || valid("abcdefghijklmnopq") || !valid("moss"))
    return 1;
  return 0;
}

int run(SDL_Window *window, const Options &opts) {
  lv_init();
  lv_tick_set_cb(SDL_GetTicks);
  auto *d = lv_display_create(width, height);
  lv_display_set_buffers(d, frame.data(), nullptr, sizeof(frame),
                         LV_DISPLAY_RENDER_MODE_FULL);
  lv_display_set_flush_cb(d, flush);

  if (opts.test) {
    mount(demo_usage());
    return run_self_tests(window);
  }

  if (opts.demo) {
    mount(demo_usage());
  } else {
    DashboardUsage initial;
    initial.live = true;
    initial.reloading = true;
    mount(initial);
  }

  char *dir = SDL_GetPrefPath("emerald", "simulator");
  if (!dir)
    return 1;
  std::string path = std::string(dir) + "pet.txt";
  SDL_free(dir);
  return interact(window, path, opts);
}

int interact(SDL_Window *window, const std::string &path, const Options &opts) {
  std::string name = load_name(path), draft;
  SDL_StopTextInput();
  show_name(name);

  LivePoller poller;
  if (!opts.demo)
    poller.start(opts.companion);

  bool editing = false;
  int zoom = 2;
  std::unique_ptr<SDL_Cursor, decltype(&SDL_FreeCursor)> hand(
      SDL_CreateSystemCursor(SDL_SYSTEM_CURSOR_HAND), SDL_FreeCursor);
  auto update_pointer = [&] {
    int x, y;
    SDL_GetMouseState(&x, &y);
    auto target = !editing && SDL_GetMouseFocus() == window
                      ? hover(x / zoom, y / zoom, SDL_GetTicks())
                      : hover(-1, -1, SDL_GetTicks());
    SDL_SetCursor(hand && target != Action::None ? hand.get()
                                                 : SDL_GetDefaultCursor());
  };
  auto rename = [&] {
    draft.clear();
    editing = true;
    SDL_StartTextInput();
  };
  int sky_index = 0;
  set_local_minutes(local_minutes_now());
  uint32_t last = SDL_GetTicks() - 125;
  for (;;) {
    if (sky_index == 0)
      set_local_minutes(local_minutes_now());
    DashboardUsage updated;
    if (poller.take_update(updated))
      update_usage(updated);

    SDL_Event e;
    if (SDL_WaitEventTimeout(&e, 16)) {
      if (e.type == SDL_QUIT) {
        poller.shutdown();
        return 0;
      }
      if (e.type == SDL_MOUSEBUTTONDOWN && e.button.button == SDL_BUTTON_LEFT &&
          !editing) {
        auto action =
            click(e.button.x / zoom, e.button.y / zoom, SDL_GetTicks());
        if (action == Action::Rename)
          rename();
        if (action == Action::Reload)
          poller.trigger_reload();
      }
      if (e.type == SDL_TEXTINPUT && editing) {
        auto next = draft + e.text.text;
        if (valid(next))
          draft = next;
      }
      if (e.type == SDL_KEYDOWN) {
        auto key = e.key.keysym.sym;
        if (editing) {
          if (key == SDLK_BACKSPACE && !draft.empty())
            draft.pop_back();
          if (key == SDLK_ESCAPE || key == SDLK_RETURN) {
            if (key == SDLK_RETURN && valid(draft)) {
              if (std::ofstream(path) << draft << std::flush)
                name = draft;
              else
                std::fprintf(stderr, "Could not save pet name\n");
            }
            editing = false;
            SDL_StopTextInput();
          }
        } else if (key == SDLK_ESCAPE) {
          poller.shutdown();
          return 0;
        } else if (key == SDLK_r && !e.key.repeat) {
          poller.trigger_reload();
        } else if (key == SDLK_t && !e.key.repeat) {
          sky_index =
              (sky_index + 1) %
              static_cast<int>(sizeof(kSkyPresets) / sizeof(kSkyPresets[0]));
          set_local_minutes(kSkyPresets[sky_index].minutes < 0
                                ? local_minutes_now()
                                : kSkyPresets[sky_index].minutes);
        } else if (key == SDLK_n && !e.key.repeat) {
          rename();
        } else if (key >= SDLK_1 && key <= SDLK_3) {
          zoom = key - SDLK_0;
          SDL_SetWindowSize(window, width * zoom, height * zoom);
        }
      }
      if (e.type == SDL_KEYDOWN || e.type == SDL_TEXTINPUT ||
          e.type == SDL_MOUSEBUTTONDOWN) {
        show_name(editing ? draft + "_" : name);
        SDL_SetWindowTitle(window, window_title(editing, sky_index).c_str());
      }
      if (e.type == SDL_MOUSEMOTION || e.type == SDL_WINDOWEVENT ||
          e.type == SDL_KEYDOWN || e.type == SDL_MOUSEBUTTONDOWN)
        update_pointer();
    }
    auto now = SDL_GetTicks();
    if (now - last >= 125) {
      render(window, now);
      last = now;
    }
  }
}
} // namespace

int main(int argc, char **argv) {
  Options opts;
  for (int i = 1; i < argc; ++i) {
    std::string arg = argv[i];
    if (arg == "--test") {
      opts.test = true;
    } else if (arg == "--demo") {
      opts.demo = true;
    } else if (arg == "--companion" && i + 1 < argc) {
      opts.companion = argv[++i];
    }
  }

  if (SDL_Init(SDL_INIT_VIDEO) != 0) {
    std::fprintf(stderr, "%s\n", SDL_GetError());
    return 1;
  }
  auto *window =
      SDL_CreateWindow(window_title(false, 0).c_str(), SDL_WINDOWPOS_CENTERED,
                       SDL_WINDOWPOS_CENTERED, emerald::width * 2,
                       emerald::height * 2, opts.test ? SDL_WINDOW_HIDDEN : 0);
  if (!window) {
    std::fprintf(stderr, "%s\n", SDL_GetError());
    return 1;
  }
  int result = run(window, opts);
  lv_deinit();
  SDL_DestroyWindow(window);
  SDL_Quit();
  return result;
}
