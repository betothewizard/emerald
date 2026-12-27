#pragma once

#include <cstdint>
#include <driver/i2c_master.h>

namespace emerald::fw {

// Initializes the ES3C28P ILI9341V SPI display, PWM backlight, and FT6336G
// capacitive touch controller.
bool hw_init();
i2c_master_bus_handle_t hw_i2c_bus();

// Sends an RGB565 pixel rectangle [x1..x2] x [y1..y2] (inclusive) to the panel.
// Performs in-place byte-swapping for SPI ILI9341 transmission.
void hw_flush_rgb565(int x1, int y1, int x2, int y2, uint16_t *pixels);

// Sets PWM backlight brightness (0..255).
void hw_set_brightness(uint8_t level);

// Polls the FT6336G touch controller. Returns true when a finger is pressed,
// writing landscape 320x240 coordinates to (x, y).
bool hw_read_touch(int &x, int &y);

} // namespace emerald::fw
