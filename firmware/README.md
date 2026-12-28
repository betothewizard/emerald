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
3. Choose a 2.4 GHz WPA2 Personal network and enter its password. Use
   **Refresh** to scan again or **Other network** to type a hidden name.
   For first-time pairing, expand **Mac companion** and enter the URL and
   device token. Leave these blank when changing only Wi-Fi.
4. Tap **Connect**. The setup network closes. Check the board for the result.
   If Wi-Fi fails, scan the new code and try again. The previous settings
   stay saved until the board gets an IP address on the new network.

To change settings, hold **BOOT** for 3 seconds while the dashboard is running,
then release. Choose **Keep saved Wi-Fi** to edit only the Mac pairing.
Tap **Skip** or **Cancel** on the board to exit. Setup expires after 10 minutes.
Without a companion the pet still works and the dashboard reads `DEMO`.

The board remembers the last five distinct networks you configured, including
the one saved by older firmware. It tries the newest first, then cycles through
the others if it cannot join. Saving a sixth network replaces the oldest.
Networks that require a web login or an enterprise identity are unsupported.
If the board joins Wi-Fi but shows `OFFLINE`, check that the network allows
devices to reach each other and supports local name discovery.

### Live usage

The Mac advertises its local hostname through Bonjour. On a trusted LAN
that allows multicast, use the name printed below instead of a DHCP address.
Keep the Mac on its normal Wi-Fi throughout setup.

```sh
(cd companion && go build -o ../build/emerald ./cmd/emerald)
./build/emerald token init  # once per Mac
echo "http://$(scutil --get LocalHostName).local:8787"
./build/emerald serve --lan --lan-interface en0
```

Enter the URL and the contents of `~/.config/emerald/device.token` in the
phone setup form. Replace `en0` if your Wi-Fi uses another interface.
The listener follows private IPv4 changes on that interface every five
seconds. The board uses lwIP mDNS and retries on its normal polling interval.
HTTP sends the token and usage in clear text. Use HTTPS for a private pairing.

### Upgrade an existing pairing over USB

On the paired Mac, pass the **exact previous URL** to the command below.
It requires OpenSSL 3 or later. No Wi-Fi switch or new password is needed.

```sh
./scripts/pair-mac http://192.168.1.10:8787
```

Stop any previous LAN listener. Run the companion with the generated
certificate and key. Keep this process running while using the board.

```sh
./build/emerald serve --lan --lan-interface en0 --require-auth-loopback \
  --token-file "$HOME/.config/emerald/device.token" \
  --tls-cert "$HOME/.config/emerald/board.crt" \
  --tls-key "$HOME/.config/emerald/board.key"
```

Flash only `firmware/build/pair-mac.bin` to the active app slot (default
`ota_0` at `0x20000`). It saves the HTTPS origin and public certificate
in NVS for an existing matching pairing. The token and Wi-Fi settings stay
on the device. After confirming `Companion live`, rebuild and flash the
regular app to the same slot. Keep the pairing build private. A Mac rename
or certificate replacement requires pairing again. The certificate lasts
three years. Changing the Mac's IP requires no new pairing.

Wi-Fi and pairing settings live in the board's NVS. They are absent from
the firmware image. Treat full flash backups as private and erase the board's
settings before giving it to someone else.

## Speaker

Connect the supplied two-pin speaker to **SPEAKER** with USB power disconnected.
Run the LAN companion on the paired Mac. Right-click emerald and choose
**Sound Effects → ESP32**, then **Test Sound**. Choose **Mac** for local
playback or **Off** to silence both. New installs default to Mac.

Tap the speaker next to the board's status badge to choose **Off**, **5%**
(default), **25%**, **50%**, **75%**, or **100%**. The board remembers the
setting after power loss. These levels scale the original PCM signal and
leave Mac playback unchanged.

The board waits for a completion signal independently of usage refreshes.
Offline events are dropped. During playback, a burst can leave one pending
chime. The board plays its own copy of `menubar/done.wav`.

To check just the speaker over USB, install uv and ESP-IDF 5.4 or Docker.
Close serial monitors and pass the board's port from the repo root.

```sh
./scripts/test-speaker /dev/cu.usbmodem...
```

This runs a RAM test and restarts the installed firmware. It sets the ES8311
mute bits first, then verifies that the normal playback path clears them.
`Chime sent` confirms transfer to I2S. Listen for the sound to check the speaker.
