#pragma once

#include <driver/gpio.h>

// Hardware pin mapping for DIYMORE ES3C28P (ESP32-S3-WROOM N16R8)
// 2.8-inch 320x240 IPS ILI9341V display + FT6336G capacitive touch.
namespace emerald::pins {

// 4-wire SPI display (ILI9341V, reset is tied to the MCU reset line)
constexpr gpio_num_t kLcdCs = GPIO_NUM_10;
constexpr gpio_num_t kLcdMosi = GPIO_NUM_11;
constexpr gpio_num_t kLcdSclk = GPIO_NUM_12;
constexpr gpio_num_t kLcdMiso = GPIO_NUM_NC;
constexpr gpio_num_t kLcdDc = GPIO_NUM_46;
constexpr gpio_num_t kLcdRst = GPIO_NUM_NC;
constexpr gpio_num_t kLcdBacklight = GPIO_NUM_45;

// Capacitive touch controller (FT6336G over I2C, address 0x38)
constexpr gpio_num_t kTouchSda = GPIO_NUM_16;
constexpr gpio_num_t kTouchScl = GPIO_NUM_15;
constexpr gpio_num_t kTouchInt = GPIO_NUM_17;
constexpr gpio_num_t kTouchRst = GPIO_NUM_18;
constexpr uint8_t kTouchI2cAddr = 0x38;

// On-board BOOT button (active low)
constexpr gpio_num_t kBootButton = GPIO_NUM_0;

} // namespace emerald::pins
