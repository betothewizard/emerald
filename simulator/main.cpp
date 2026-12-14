#include "defaults.hpp"
#include "scene.hpp"
#include <SDL.h>
#include <array>
#include <cstdio>
#include <cstdlib>
#include <fstream>
#include <lvgl.h>
#include <string>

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

int interact(SDL_Window *window, const std::string &path);

int run(SDL_Window *window, bool test) {
  lv_init();
  lv_tick_set_cb(SDL_GetTicks);
  auto *d = lv_display_create(width, height);
  lv_display_set_buffers(d, frame.data(), nullptr, sizeof(frame),
                         LV_DISPLAY_RENDER_MODE_FULL);
  lv_display_set_flush_cb(d, flush);
  mount({35, 60, 72, 24, 48, 16});
  if (test) {
    // Capture the expected idle frame at the end of the reaction.
    render(window, 1900);
    Frame initial = frame;
    render(window, 1000);
    Frame idle = frame;
    if (initial == idle)
      return 1;
    tap(0, 0, 1000);
    render(window, 1000);
    if (frame != idle)
      return 1;
    tap(160, 120, 1000);
    render(window, 1000);
    if (frame == idle)
      return 1;
    render(window, 1900);
    if (frame != initial)
      return 1;
    if (valid("   ") || valid("abcdefghijklmnopq") || !valid("moss"))
      return 1;
    return 0;
  }
  char *dir = SDL_GetPrefPath("emerald", "simulator");
  if (!dir)
    return 1;
  std::string path = std::string(dir) + "pet.txt";
  SDL_free(dir);
  return interact(window, path);
}

int interact(SDL_Window *window, const std::string &path) {
  std::string name = load_name(path), draft;
  SDL_StopTextInput();
  show_name(name);
  bool editing = false;
  int zoom = 2;
  uint32_t last = SDL_GetTicks() - 125;
  for (;;) {
    SDL_Event e;
    if (SDL_WaitEventTimeout(&e, 16)) {
      if (e.type == SDL_QUIT)
        return 0;
      if (e.type == SDL_MOUSEBUTTONDOWN && !editing) {
        tap(e.button.x / zoom, e.button.y / zoom, SDL_GetTicks());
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
        } else if (key == SDLK_ESCAPE)
          return 0;
        else if (key == SDLK_n && !e.key.repeat) {
          draft.clear();
          editing = true;
          SDL_StartTextInput();
        } else if (key >= SDLK_1 && key <= SDLK_3) {
          zoom = key - SDLK_0;
          SDL_SetWindowSize(window, width * zoom, height * zoom);
        }
      }
      if (e.type == SDL_KEYDOWN || e.type == SDL_TEXTINPUT) {
        show_name(editing ? draft + "_" : name);
        SDL_SetWindowTitle(
            window, editing
                        ? "name your pet  /  enter to save  /  esc to cancel"
                        : "emerald  /  1-3 zoom  /  N rename");
      }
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
  const bool test = argc == 2 && std::string(argv[1]) == "--test";
  if (SDL_Init(SDL_INIT_VIDEO) != 0) {
    std::fprintf(stderr, "%s\n", SDL_GetError());
    return 1;
  }
  auto *window = SDL_CreateWindow(
      "emerald  /  1-3 zoom  /  N rename", SDL_WINDOWPOS_CENTERED,
      SDL_WINDOWPOS_CENTERED, emerald::width * 2, emerald::height * 2,
      test ? SDL_WINDOW_HIDDEN : 0);
  if (!window) {
    std::fprintf(stderr, "%s\n", SDL_GetError());
    return 1;
  }
  int result = run(window, test);
  lv_deinit();
  SDL_DestroyWindow(window);
  SDL_Quit();
  return result;
}
