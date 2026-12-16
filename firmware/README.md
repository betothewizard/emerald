# emerald firmware (ESP32-S3)

ESP-IDF 5.4 firmware for the **DIYMORE ES3C28P** (ESP32-S3-WROOM N16R8:
16 MB QIO flash, 8 MB Octal PSRAM, 2.8-inch 320 × 240 ILI9341V IPS panel,
FT6336G capacitive touch).

The firmware shares the scene and quota parser with the desktop apps.
Only the simulator and macOS menu bar define `EMERALD_DESKTOP` for mouse
input and tooltips. The board checks quota expiry before discarding reset times.

## pinout (`main/pins.hpp`)

| Function | GPIO |
| --- | --- |
| LCD CS / MOSI / SCLK / DC | 10 / 11 / 12 / 46 |
| LCD Reset | tied to chip reset |
| Backlight (PWM, active high) | 45 |
| Touch SDA / SCL / RST / INT (`0x38`) | 16 / 15 / 18 / 17 |
| BOOT button | 0 |

## build

With local ESP-IDF (`idf.py`) **or** Docker installed:

```sh
./scripts/firmware build
```

This outputs `firmware/build/emerald.bin`.

## configure & flash

Install ESP-IDF v5.4+ locally (or use `esptool.py` with the built artifacts),
configure Wi-Fi, timezone (`ICT-7` default), and companion URL via menuconfig,
then flash over USB-C:

```sh
cd firmware
idf.py set-target esp32s3
idf.py menuconfig        # Emerald Configuration -> Wi-Fi / Companion URL / TZ
idf.py -p /dev/cu.usbmodem* flash monitor
```

If Wi-Fi or Companion URL is left blank, emerald runs cleanly offline as a
standalone desk pet with touch interaction and saved NVS pet name.
