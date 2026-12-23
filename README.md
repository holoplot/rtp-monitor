![License](https://img.shields.io/badge/license-MIT-blue)
![Go](https://img.shields.io/badge/Go-1.26-blue)
![Platform](https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-blue)

# rtp-monitor

**A terminal monitor for AES67, Ravenna and other RTP audio streams.**
It finds the streams on your network, subscribes to them and shows what is
in them: levels, spectrum, waveform, test tone measurements, glitches and
transport faults, side by side in a tiling terminal UI. It can record any
stream to WAV and runs headless for logging.

![rtp-monitor with meters, spectrogram, spectrum and oscilloscope panes](site/img/hero.png)

## Features

- **Discovery**: streams announced via SAP or mDNS (Ravenna sessions), or loaded from SDP files
- **Tiling terminal UI**: zellij-style panes, each bound to one stream, that you can add, move, stack, resize, zoom, arrange as a grid and close
- **Meters**: live peak meters for every channel
- **Audio analysis**: spectrum analyzer, spectrogram, test tone analyzer (frequency, level, THD, THD+N, SNR) and oscilloscope for any channel of a stream
- **Glitch detection**: dropouts, clicks, replayed packets and clipping on program material, logged next to packet loss, reordering and timestamp faults
- **Stream details**: SDP, packet statistics and an RTCP log per stream
- **WAV recording**: record any number of streams at the same time, each in its own pane
- **PTP monitor**: with sufficient privileges, PTP time transmitters are monitored and their equivalent RTP timestamp is shown in the stream details
- **Headless mode**: command-line monitoring without UI, for automation and logging
- **FPGA RX streaming**: support for the Ravenna FPGA stream receiver (Linux with special hardware only)

## Quick start

```bash
go install github.com/holoplot/rtp-monitor@latest
rtp-monitor
```

Or download a binary for Linux, macOS or Windows from the
[releases page](https://github.com/holoplot/rtp-monitor/releases).

The stream picker opens at startup. Select a stream and press `m` for
meters, `a` for the spectrum, `g` for the glitch detector and so on; each
key opens a new pane. `Ctrl+w` enters Pane mode for arranging the panes.

## Screenshots

| | |
|---|---|
| ![The stream picker](site/img/picker.png) | ![Moving a pane in Move mode](site/img/move.png) |
| The stream picker floats over the panes | Move mode: the moving pane (magenta) and its target (orange) |
| ![Glitch detector and meters](site/img/glitches.png) | ![Tone analyzer and spectrum](site/img/tone.png) |
| The glitch detector catching dropouts, clicks and lost packets | Tone analyzer and spectrum of a 1 kHz reference tone |

## Installation

### Binaries

Release builds for Linux (amd64, arm64), macOS (amd64, arm64) and Windows
(amd64) are attached to each [release](https://github.com/holoplot/rtp-monitor/releases).

### Build from source

Requires Go 1.26 or later.

```bash
git clone https://github.com/holoplot/rtp-monitor.git
cd rtp-monitor
go mod download
go build -o rtp-monitor
```

### Build with make

The project includes a Makefile for easy development:

```bash
make build      # Build the application
make run        # Build and run the application
make clean      # Clean build artifacts
make test       # Run tests
make version    # Show version information
make release    # Build for multiple platforms
```

### Version information

The application uses `git describe` to automatically determine version information:

- **On a git tag**: `v1.0.0`
- **After a tag**: `v1.0.0-5-gabcdef0` (5 commits after v1.0.0)
- **With changes**: `v1.0.0-5-gabcdef0-dirty`
- **No tags**: `abcdef0` (commit hash only)

```bash
# Check embedded version info
./rtp-monitor version
# Output: v0.8-12-ga55f82b-dirty (commit: a55f82b, built: 2025-12-03 09:42:30 UTC, go: go1.25.4 X:nodwarf5)

# Build with custom version (optional)
make build VERSION=v2.0.0-custom

# View build variables
make version
```

## Usage

### Terminal UI

Launch the interactive terminal interface:

```bash
./rtp-monitor
```

You can also load SDP files for manual stream configuration:

```bash
./rtp-monitor --sdp stream1.sdp --sdp stream2.sdp
```

### Headless mode

Run in headless mode for automated monitoring without UI:

```bash
# Basic headless mode - logs discovered/disappeared streams
./rtp-monitor --headless

# Monitor specific streams by ID hash with periodic reports
./rtp-monitor --headless --hash 71cb8481ed --hash 850fab871a
```

**Note**: `--hash` can only be used with `--headless`. When monitoring specific streams, the application will:
- Create RTP receivers for each monitored stream
- Report packet rates and sequence errors periodically
- Log when monitored streams appear or disappear

### Command line options

```bash
Usage:
  rtp-monitor [flags]

Flags:
    --headless                   Run in headless mode (no UI)
-h, --help                       help for rtp-monitor
    --interface stringArray      Network interface to use (can be used multiple times)
    --no-mdns                    Disable mDNS discovery
    --no-sap                     Disable SAP discovery
    --report-interval duration   Report interval for stream monitoring in headless mode (default 1s)
    --hash stringArray           Stream ID hash to monitor in headless mode (can be used multiple times)
    --sdp stringArray            SDP file to parse (can be used multiple times)
-v, --version                    version for rtp-monitor
    --wav string                 Folder to save WAV files
```

## Terminal UI

The UI is a tiling layout of panes, similar to zellij. Each pane is bound to
one stream, so you can for example watch the meters of one stream while
recording two others. New panes are opened from the stream picker, a floating
list of all discovered streams. Discovery runs all the time, whether the picker
is shown or not.

Panes survive their stream disappearing: the pane is greyed out, the title says
`offline`, and the pane reattaches when the stream is announced again. A
record pane keeps writing while packets arrive and starts new files if the
stream's format changes. WAV files cannot exceed 4 GiB, so long recordings are
split before they reach that size and continue in files with a `.1`, `.2`, …
suffix.

### Modes

Keys are grouped into modes, like in zellij. The status bar at the bottom
shows the current mode and its keys. `Esc` or `Enter` returns to Normal mode
(except `Enter` with a swap target selected in Move mode, see below).

| Mode | Enter with | Keys |
|---|---|---|
| Normal | | keys go to the focused pane · `n` stream picker · `Tab` / `Shift+Tab` cycle focus · `c` copy · `q` or `Ctrl+c` quit |
| Pane | `Ctrl+w` | `←↓↑→` / `hjkl` move focus · `x` close · `f` zoom · `t` flip split direction · `g` arrange as grid · `c` copy · `r` Resize mode · `m` Move mode |
| Resize | `r` in Pane mode | `←↓↑→` / `hjkl` grow toward a side · `HJKL` shrink · `+` or `=` / `-` grow / shrink |
| Move | `m` in Pane mode | `←↓↑→` / `hjkl` select a swap target · `Tab` select the next pane · `Enter` swap the focused pane with the target · `Shift+←↓↑→` / `HJKL` put the focused pane on that side of the target |

In Move mode the focused pane is the one being moved and has a magenta
border. The arrow keys select a swap target, starting from the current target,
so you can walk several panes away; it is shown with an orange border.
Nothing moves until `Enter` swaps the two panes. Instead of swapping,
`Shift+←↓↑→` (or `HJKL`) takes the focused pane out of its place and puts it
on that side of the target, which then shares its space with it. For example,
select the pane above and press `Shift+↓` to stack a full-height pane under it.
You stay in Move mode for further moves, and `Esc` leaves without moving.

`Ctrl+w` also leaves any mode. The key scheme avoids zellij's and tmux's
default bindings, so rtp-monitor runs inside either without conflicts.

### Stream picker

`n` opens the picker over the panes. It opens by itself at startup and when the
last pane is closed, and stays open while no pane is open.

- `↑`/`k`, `↓`/`j`, `Page Up`, `Page Down`, `Home`, `End`: select a stream
- `m`: meters · `R`: record WAV files · `d`: details · `s`: SDP · `r`: RTCP log · `a`: spectrum analyzer · `w`: spectrogram · `t`: tone analyzer · `o`: oscilloscope · `g`: glitch detector · `f`: FPGA RX (Linux with the Ravenna FPGA device only)
- `c`: copy the selected stream's SDP to the clipboard
- `Esc` or `n`: close the picker
- `q`: quit

New panes are placed automatically by splitting the largest pane. `g` in Pane
mode rearranges all panes into an even grid (e.g. 3×2 for six panes). The picker
stays open, so you can open several panes in a row.

### Other panes

- `↑`/`k`, `↓`/`j`, `Page Up`, `Page Down`, `Home`, `End`: scroll
- `c`: copy the pane's content to the clipboard
- `Enter`: retry after an error

### Analysis panes

These panes analyse one channel of one source of the stream at a time.

- `←`/`h`, `→`/`l`: select the previous or next channel
- `[`, `]`: select the previous or next source (streams with several sources only)
- `Enter`: retry after an error

**Spectrum** (`a`) shows the levels of one channel from 20 Hz to the Nyquist
frequency on a log scale, from -120 to 0 dBFS. It uses an 8192-point FFT
with a Hann window: 5.9 Hz per bin at 48 kHz. A full-scale sine reads 0 dB.
Peaks are held for a second, then fall.

**Spectrogram** (`w`) is a scrolling waterfall of the same range: time runs
left to right, frequency bottom to top, and colour shows the level from dark
(-120 dBFS) through blue, purple and orange to white (0 dBFS). Tones show up
as lines, gaps in the audio as dark columns. `+` and `-` change the speed
from 0.05 to 1 second per column; the bottom row shows the age of the
columns. Each column is a 4096-point FFT (11.7 Hz per bin at 48 kHz). `c`
copies the latest column as `Hz,dBFS` lines.

**Tone** (`t`) measures a test tone, such as a 1 kHz sine from a generator:

- **Frequency** to a thousandth of a hertz, from the phase advance of the
  tone between two FFTs 2048 samples apart. With the minimum and maximum
  since the last reset and their span in ppm, this shows clock and sample
  rate offsets and drift.
- **Level** in dBFS, where a full-scale sine reads 0 dB, with its minimum and
  maximum.
- **THD** (harmonics 2 to 10, as far as they lie below Nyquist), **THD+N**
  and **SNR**, and the level of each harmonic relative to the fundamental.

It uses an 8192-point FFT with a 7-term Blackman-Harris window, whose
sidelobes stay below -180 dB, so leakage does not limit measurements of
24-bit audio. The tone is the strongest component above 20 Hz; when it
carries less power than everything else together, the pane reports that
there is no steady tone. `r` resets the minimum and maximum. `c` copies the
measurements.

**Oscilloscope** (`o`) draws the waveform with braille dots (2×4 per cell)
over a grid of ten divisions. It triggers on rising zero crossings, with a
little hysteresis against noise, and interpolates the crossing between
samples, so periodic signals stand still; the trigger point sits 10% from
the left. Without a crossing it shows the latest samples and says
"no trigger".

- `+`, `-`: timebase, from 50 µs to 10 ms per division
- `↑`/`k`, `↓`/`j`: vertical gain, from ±1 to ±0.001 of full scale
- `Space`: freeze or resume the trace
- `c`: copy the samples on screen as `ms,value` lines, time relative to the
  trigger point

### Glitch detector

`g` in the stream picker opens a pane that watches every channel of every
source for faults in the audio and logs them, with the RTP sequence number
of the packet and the sample within it, next to the transport faults of the
same moment. A click at the moment of a lost packet points at the network; a
click without one, at the sender. It works on program material and needs no
test signal.

| Event | Meaning |
|---|---|
| `LOSS` | Packets missing from the sequence |
| `REORDER` | A packet older than the last one, i.e. late |
| `DUPLICATE` | The same packet twice, e.g. when two interfaces receive it |
| `TS JUMP` | The RTP timestamp does not continue from the previous packet |
| `REPEAT` | Packets identical to earlier ones, as when a sender replays its buffer |
| `DROPOUT` | A run of exact zeros (1 to 200 ms) right after audio |
| `CLICK` | A spike the signal cannot explain |
| `CLIP` | Three or more samples in a row at full scale |

Clicks are found with linear prediction: each channel is predicted from its
last 16 samples. A sample counts as a click when the prediction misses it by
far more than the local level, predicting it backwards from the samples after
it misses as well, and the signal is calm again a few milliseconds later. A
change in the material is only missed going forwards, and a drum hit keeps
the error high, so neither counts. The threshold is 14× (23 dB) the local
level by default; `+` and `-` change it from 6× to 30×. Spikes below
-80 dBFS are ignored.

Events on every channel at once, and transport events, are highlighted: they
point at the stream rather than the material. Repeats of one kind within
250 ms are merged into one line with a count. The header counts events per
type since the last reset (`r`) and names channels with a DC offset above
-60 dBFS.

Periodic test signals, such as a generated 1 kHz tone, repeat their packets
exactly; such repetition is not reported. A replay is only reported when the
packets before it repeated nothing.

### Mouse

- Click a pane to focus it; click a row in the stream picker to select it, or
  outside the picker to close it
- Drag the border between two panes to resize them
- Drag a pane by its title bar onto another pane to swap them
- Use the mouse wheel to scroll the pane under the pointer
- Hold `Shift` while dragging to select text (in most terminals)

When recordings are running, quitting asks for confirmation. All WAV files are
finalized on exit.

## Dependencies

- [Cobra](https://github.com/spf13/cobra): CLI framework
- [Bubble Tea v2](https://github.com/charmbracelet/bubbletea): Terminal UI framework
- [Lip Gloss v2](https://github.com/charmbracelet/lipgloss): Terminal styling and layout

## Contributions welcome!

rtp-monitor grows with the people who use it. Bug reports, ideas and pull
requests are all welcome, whether it's a new pane, support for another
device, a fix for a stream that confuses the parser, or a typo in this
README.

- **Found a bug?** [Open an issue](https://github.com/holoplot/rtp-monitor/issues)
  with what you saw and, if you can, the stream's SDP (`c` in the stream
  picker copies it).
- **Have an idea?** Open an issue to talk it through before you build it.
- **Sending a change?** Fork the repository, make your change on a branch
  and open a pull request. Run `make test` and `make vet` first.

The project website is a static page in [`site/`](site/), deployed to GitHub
Pages by [`.github/workflows/pages.yml`](.github/workflows/pages.yml).

## License

This project is licensed under the MIT License - see the LICENSE file for details.
