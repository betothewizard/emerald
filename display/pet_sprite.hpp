#pragma once
#include <array>
#include <cstdint>

namespace emerald {

constexpr int pet_sprite_size = 32;

struct PetPose {
  bool blink = false;
  int glance = 0; // -1 = left, 0 = center, 1 = right
  bool happy = false;
};

using PetGrid = std::array<std::array<char, pet_sprite_size>, pet_sprite_size>;

// Single source of truth 32x32 pixel-art Mầm lá sprite:
// - macOS Menu Bar renders 1:1 (32x32px @2x = 16x16pt Retina)
// - Shared LVGL scene renders 3x3 logical blocks (96x96 on 320x240)
inline constexpr std::array<const char *, pet_sprite_size> kPetBaseSprite = {
    "................................", "................................",
    "................................", "................................",
    "...................oo...........", "...........ooo....oyyo..........",
    "..........oyygo..ogyygo.........", ".........oggygoooogggo..........",
    "..........ooggddddgoo...........", "............oooddoo.............",
    "............oooddooo............", "..........ooLLLLLLLLoo..........",
    "........ooLLLLLLLLLLLLoo........", ".......oBBLLLLLLLLLLLLBBo.......",
    "......oBBWWBBBBBBBBBBBBBBo......", ".....oBBBWBBBBBBBBBBBBBBBBo.....",
    "....oBBBBBBBBBBBBBBBBBBBBBBo....", "....oBBBBBBBBBBBBBBBBBBBBBBo....",
    "...oBBBBBBBBBBBBBBBBBBBBBBBBo...", "...oBBBBBBBBBBBBBBBBBBBBBBBBo...",
    "...oBBBBBBBBBBBBBBBBBBBBBBBBo...", "...oBBBBBBBBBBBBBBBBBBBBBBBBo...",
    "....oBBBBBBBBBBBBBBBBBBBBBBo....", "....oSSBBBBBBBBBBBBBBBBBBSSo....",
    ".....oSSSSSSSSSSSSSSSSSSSSo.....", "......oSSSSSSSSSSSSSSSSSSo......",
    ".......ooSSSSSSSSSSSSSSoo.......", ".........oooooooooooooo.........",
    "................................", "................................",
    "................................", "................................",
};

constexpr bool pet_palette_rgb(char ch, uint32_t &rgb) {
  switch (ch) {
  case 'o':
    rgb = 0x0b1931; // crisp dark ink outline
    return true;
  case 'L':
    rgb = 0x72f9be; // soft top rim highlight
    return true;
  case 'B':
    rgb = 0x1ed494; // main emerald body
    return true;
  case 'S':
    rgb = 0x0e9b74; // clean bottom shadow
    return true;
  case 'W':
    rgb = 0xebfff4; // tiny specular shine
    return true;
  case 'g':
    rgb = 0x76dd45; // sprout leaf main
    return true;
  case 'y':
    rgb = 0xc9fb6e; // sprout leaf highlight
    return true;
  case 'd':
    rgb = 0x43a83e; // sprout leaf base/stem
    return true;
  case 'E':
    rgb = 0x0b1931; // eyes & mouth
    return true;
  case 'P':
    rgb = 0xff96a2; // soft blush
    return true;
  case 'H':
    rgb = 0xff628c; // happy blush & heart
    return true;
  default:
    return false;
  }
}

inline PetGrid compose_pet_sprite(const PetPose &pose = {}) {
  PetGrid grid{};
  for (int y = 0; y < pet_sprite_size; ++y) {
    for (int x = 0; x < pet_sprite_size; ++x) {
      grid[y][x] = kPetBaseSprite[y][x];
    }
  }

  constexpr int eye_y = 17;
  constexpr int lx = 10;
  constexpr int rx = 21;
  const int glance = pose.happy ? 0 : (pose.glance > 0) - (pose.glance < 0);

  for (int cx : {lx, rx}) {
    for (int dx = -2; dx <= 1; ++dx)
      grid[eye_y][cx + dx] = 'E';
    if (!pose.blink) {
      int px = cx - 1 + glance;
      grid[eye_y + 1][px] = 'E';
      grid[eye_y + 1][px + 1] = 'E';
      grid[eye_y + 2][px] = 'E';
      grid[eye_y + 2][px + 1] = 'E';
    }
  }

  const char blush = pose.happy ? 'H' : 'P';
  grid[eye_y + 3][lx - 3] = blush;
  grid[eye_y + 3][lx - 2] = blush;
  grid[eye_y + 3][rx + 1] = blush;
  grid[eye_y + 3][rx + 2] = blush;

  grid[eye_y + 3][15] = 'E';
  grid[eye_y + 3][16] = 'E';
  if (pose.happy)
    grid[eye_y + 2][17] = 'E';

  return grid;
}

} // namespace emerald
