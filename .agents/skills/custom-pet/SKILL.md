---
name: custom-pet
description: >-
  Interactively design and install a custom 32x32 pixel-art pet skin and name
  for emerald. Asks the user about species/shape, colors, head accessory, eye
  vibe, and pet name, renders 32x32 scene + 1:1 macOS Menu Bar previews, updates
  display/pet_sprite.hpp (shared by macOS Menu Bar, Popover, SDL simulator, and
  ESP32-S3), and verifies builds. Trigger on "/custom-pet", "custom pet",
  "customize pet", "new pet skin", or "redesign pet".
---

# Custom Pet Designer for emerald

Design a personalized 32×32 pixel-art desk pet and install it into emerald's
single-source-of-truth sprite (`display/pet_sprite.hpp`), automatically updating
the macOS Menu Bar icon, Popover, SDL2 desktop simulator, and ESP32-S3 firmware
in one shot.

## Step 1 — Gather the user's vibe (one quick round)

If the user already gave a full brief (e.g. *"orange cat with sunglasses named
Mochi"*), skip redundant questions and move straight to Step 2.

Otherwise, ask **one compact batch** of questions using your interactive
question tool (`ask_question` / `AskUserQuestion`) if available, or a short
numbered list in chat:

1. **Shape / Species** — e.g. Mochi Bean *(default)*, Cat, Mushroom, Little Ghost, Duck, or custom.
2. **Color Palette** — e.g. Emerald Mint *(default)*, Warm Peach, Soft Lavender, Matcha Cream, Charcoal, or custom.
3. **Head Accessory** — e.g. Two Sprout Leaves *(default)*, Single Leaf, Headphones, Wizard Hat, Tiny Crown, None.
4. **Eye Vibe & Optional Name** — e.g. Nonchalant half-lidded *(default)*, Cute round dots, Sleepy horizontal lines, Sunglasses — plus an optional pet name (1–16 ASCII chars: letters, digits, spaces, `-`, `_`).

Keep it lightweight — never turn this into a long form.

## Step 2 — Draft 2–4 crisp 32×32 candidates & render a preview

Follow these pixel-art rules so the pet looks crisp both at **3×3 (`96×96`)** in
the LVGL scene and at **1:1 (`32×32px` = `16×16pt` @2x Retina)** in the macOS
Menu Bar:

- **Canvas:** exact `32×32` ASCII grid (`'.'` = transparent).
- **Safe bounds:** keep all non-transparent pixels (including outline) inside
  `x = 3..28`, `y = 4..27` so the sprite is centered in the Menu Bar icon and
  sits cleanly on the ground shadow in `display/scene.cpp`.
- **Clean shading (no noisy textures):** use a 3-tone body (`L` top rim highlight,
  `B` main body, `S` bottom shadow), a tiny upper-left specular glint (`W`), and
  a crisp 4-connected dark ink outline (`o`).
- **Readable face at 16pt:** keep eyes (`E`), blush (`P` idle / `H` happy), and
  mouth bold and high-contrast against `B`. For animal silhouettes (cats,
  foxes, etc.), give ears crisp 1px pointed tips rather than flat 2px tops, and
  double-check mouth curvature so smiles (`w` / `‿`) never read as an accidental
  frown (`^`).

Write the candidates to a gitignored JSON file (`build/pet-candidates.json`):

```json
{
  "palette": {
    "o": "#0b1931",
    "L": "#72f9be",
    "B": "#1ed494",
    "S": "#0e9b74",
    "W": "#ebfff4",
    "g": "#76dd45",
    "y": "#c9fb6e",
    "d": "#43a83e",
    "E": "#0b1931",
    "P": "#ff96a2",
    "H": "#ff628c"
  },
  "options": [
    { "label": "A", "grid": ["...32 chars...", "...32 rows total..."] },
    { "label": "B", "grid": ["...32 chars...", "...32 rows total..."] }
  ]
}
```

Render the comparison sheet (zero external Python dependencies):

```sh
python3 .agents/skills/custom-pet/scripts/preview_pet.py \
  build/pet-candidates.json build/pet-preview.png
```

**Inspect `build/pet-preview.png` yourself first** to check for clipped pixels,
asymmetry, weak contrast, or muddy Menu Bar icons. Fix any flaws, then show the
preview image to the user and let them pick an option or mix elements (e.g.
*"body of B + accessory of A"*).

## Step 3 — Install into emerald's single source of truth

Once the user approves a design:

1. **Update `display/pet_sprite.hpp`:**
   - Store the base body + accessory + outline (without dynamic face pixels) in
     `kPetBaseSprite` (`32` strings of `32` chars).
   - Map every palette character in `pet_palette_rgb(char ch, uint32_t &rgb)`
     (keep `'.'` returning `false` for transparency).
   - Implement `compose_pet_sprite(const PetPose &pose)` so all 4 poses remain
     distinct and expressive:
     - `idle` (default)
     - `blink` (`pose.blink == true`)
     - `glance` (`!pose.happy && pose.glance > 0`)
     - `happy` (`pose.happy == true`, brighter blush `H` + happy mouth/smirk)
   - Keep `display/pet_sprite.hpp` header-only with zero LVGL or Cocoa includes.

2. **Update `display/display_test.cpp` (only if `'B'` color changed):**
   - `display_test.cpp` verifies `idle != blink`, `idle != glance`,
     `idle != happy`, transparent `'.'`, and `pet_palette_rgb('B', rgb)`.
     Update the expected hex for `'B'` if the user picked a non-emerald body
     color.

3. **Handle pet name (if the user requested one):**
   - Validate 1–16 ASCII chars (`[A-Za-z0-9 _-]`, not all spaces).
   - **Local Mac preference (default, keeps git diff focused on art):** write
     the name to `~/Library/Application Support/emerald/simulator/pet.txt`
     (read by both `Emerald.app` and the SDL simulator).
   - **Baked-in default (only if the user wants it flashed to ESP32-S3 or as
     their fork's default):** update `default_pet_name` in `display/defaults.hpp`
     and the matching `static_assert` in `display/display_test.cpp`.

## Step 4 — Format, verify, and preview live

Run formatting and checks from the repo root:

```sh
.tools/bin/clang-format -i display/pet_sprite.hpp display/display_test.cpp
./scripts/check
```

Then verify the display targets available on the user's machine:

- **macOS Menu Bar (if on macOS):**
  ```sh
  ./scripts/menubar --test
  ./scripts/menubar
  ```
  Tell the user their new pet is already live in the top-right macOS Menu Bar
  and popover!
- **SDL2 Simulator (if `sdl2` is installed):**
  ```sh
  SDL_VIDEODRIVER=dummy ./scripts/simulator --test
  ```
- **ESP32-S3 Firmware (if the user asks to rebuild/flash hardware):**
  ```sh
  ./scripts/firmware build
  ```

Do **not** commit or open a PR unless the user asks. If they want to showcase
their custom pet in a fork or PR, remind them to refresh
`docs/screenshots/emerald.png` and `docs/screenshots/skies.png` too.
