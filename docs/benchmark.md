# Pre-plugin baseline

Measured at [74c721d](https://github.com/betothewizard/emerald/commit/74c721d889c2eefefceef54dca5ea70570ddc5ab)
on an Apple M2 Pro, macOS 26.5.2 arm64. No plugin manager or separately
installed packages exist in this build. All three adapters are built in.

## Build sizes

| Artifact | Bytes | Static DRAM (bytes) |
| --- | ---: | ---: |
| Mac app including companion and plist | 10,108,757 | — |
| Menu bar executable | 784,656 | — |
| Go companion | 9,323,266 | — |
| ESP32-S3 default (`-Og`) | 583,616 | 276,808 |
| ESP32-S3 size-optimized (`-Os`) | 526,592 | 276,368 |

The app total sums file lengths. Firmware size covers the application image
alone. Static DRAM sums `.dram0.data` and `.dram0.bss` from the ELF. Both images
fit the [RFC 001](plugin-rfc.md#pilot-acceptance-criteria) target of less
than 1 MiB. The size-optimized build leaves 521,984 bytes to that threshold.
Production defaults are unchanged.

## Runtime

| Process | Ready (ms) | Idle CPU | Idle footprint (bytes) | Idle energy (mJ / 10 s) |
| --- | ---: | ---: | ---: | ---: |
| Menu | 63.80 | 0.1110% | 13,583,080 | 17.4919 |
| Companion | 50.03 | 0.0036% | 7,029,360 | 0.0692 |

The companion peaked at **8,569,480 bytes** and used **33.58 mJ** across five
refreshes (median of three batches). [Raw samples](benchmark.jsonl) include
the spread. Menu bar idle energy ranged from 1.45 to 17.76 mJ, so small
changes in energy are inconclusive.

Each runtime row is the median of three fresh processes. The menu bar runs in demo
mode with its popover closed. Launch ends at AppKit's finished-launching flag.
The companion runs separately on loopback. Readiness ends at the first
successful health response, before providers necessarily finish. Both include
process creation and polling overhead. Filesystem caches stay warm between runs.

After a one-second settling period, sample ten idle seconds. CPU is a percentage
of one core. Memory is macOS physical footprint at the end of idle and the
largest sample during five sequential forced refreshes (roughly 2 ms polling).
The runner verifies 50% usage from each synthetic CLI on every refresh.
Energy uses the change in each process's `ri_energy_nj` counter. A zero delta
can reflect counter resolution. A missing counter is reported as null.

These are process measurements. They exclude child CLI costs, real accounts,
network latency, whole-system battery drain and open-popover rendering.
No board was flashed. Actual 8 FPS, heap use and power on the ESP32 remain
unverified. Treat short idle and launch measurements as estimates.

## Reproduce

Use a logged-in Mac with Xcode 26.4.1 (Apple Clang 21), system Python 3.9.6,
CMake 3.31.10, Go 1.26.2 (default flags, GOARM64 v8.0) and Docker.
The CMake Release build uses `-O3 -DNDEBUG`. ESP-IDF v5.4 uses Xtensa GCC
14.2.0, LCD ILI9341 2.1.0, CMake utilities 0.5.3 and LVGL 9.2.2.

Run from the repository root. The export keeps local credentials, ignored
build caches and custom firmware settings out of the measured source.

```sh
export PATH="$PWD/.tools/bin:$PATH"
rev=74c721d
out=$(mktemp -d)
git archive "$rev" | tar -x -C "$out"
(
  set -e
  cd "$out"
  cmake -S . -B build/menubar -DCMAKE_BUILD_TYPE=Release -DEMERALD_MENUBAR=ON -DBUILD_TESTING=ON
  ./scripts/menubar --build-only
  image=espressif/idf@sha256:f1e9f69dc052b9afc7801ca884e0ef40c17e014bb05ce73d9c09d29290bd17fb
  for mode in default size; do
    if [ "$mode" = size ]; then
      printf '\nCONFIG_COMPILER_OPTIMIZATION_SIZE=y\n' >> firmware/sdkconfig.defaults
      mv firmware/sdkconfig sdkconfig.original
    fi
    docker run --rm -v "$PWD:/project" -w /project/firmware "$image" bash -c \
      'idf.py build && wc -c build/emerald.bin && xtensa-esp32s3-elf-size -A build/emerald.elf | grep -E "dram0[.](data|bss)"'
  done
)
/usr/bin/python3 scripts/benchmark/run.py "$out/build/Emerald.app" > "$out/results.jsonl"
cat "$out/results.jsonl"
```

## Compare a change

Repeat with `rev=HEAD` in a fresh export. Compare like build modes and report
candidate minus baseline for each metric. Keep per-run results and repeat noisy
changes before attributing them to code. Use the same successful provider set
for both refresh tests. Record package bytes separately from core bytes.

During the pilot, also compare absent, disabled, enabled and removed states.
Check for zero absent package bytes, zero disabled workers and polls, stable
core hashes, a 16 KiB manifest limit and a 15-second timeout. These checks
need the plugin manager and cannot be scored on this baseline.
