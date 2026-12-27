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

## Flash and connect

Flash over USB with ESP-IDF 5.4 after building.

```sh
cd firmware
idf.py -p /dev/cu.usbmodem* flash
```

1. Scan the first QR code to join the private `emerald-XXXX` Wi-Fi network.
   Stay connected if your phone warns that it has no internet.
2. Scan the next QR code or open `http://192.168.4.1` on that device.
3. Enter a 2.4 GHz WPA2 home network and password. For live usage, expand
   **Mac companion** and enter both the URL and the device token.
4. Tap **Connect**. The setup network closes. Check the board for the result.
   If Wi-Fi fails, scan the new code and try again. The previous settings
   stay saved until the board gets an IP address on the new network.

To change settings, hold **BOOT** for 3 seconds while the dashboard is running,
then release. Leave both fields in a section blank to keep its saved values.
Tap **Skip** or **Cancel** on the board to exit. Setup expires after 10 minutes.
Without a companion the pet still works and the dashboard reads `DEMO`.

Wi-Fi and pairing settings live in the board's NVS. They are absent from
the firmware image. Treat full flash backups as private and erase the board's
settings before giving it to someone else.
