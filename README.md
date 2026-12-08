# Satisplanner

Visual factory and power planner for Satisfactory 1.2.

## Ways to Run

- **Website**: Use the hosted web app at `https://satisplanner.markmartinez.ca`.
- **Prebuilt Downloads**: Grab the latest standalone executables and desktop installers from [GitHub Releases](https://github.com/RakkenTi/Satisplanner/releases/latest).
- **Standalone Executable (`standalone/`)**: Single self-contained Go binary (about 7 to 8 MB, no external runtime) for Linux, Windows, and macOS. It serves the embedded app locally, opens your browser (or a chromeless window with `--app`), and saves `plan.json` to your OS config directory.
- **Native Desktop App (`src-tauri/`)**: Lightweight Tauri v2 window powered by the OS native WebView (no bundled Chromium), with local `plan.json` persistence and native Save File dialogs for JSON blueprint exports.

## Features

- **Satisfactory 1.2 Data**: 179 items, 24 machines, 314 recipes (including 127 alternates, Tier 9 chains, and all power generators), plus 1.2 game mode recipe cost and power multipliers.
- **Drag-from-Port**: Drag any input or output handle onto empty space to spawn and connect compatible recipes, splitters, mergers, external imports, or AWESOME Sinks.
- **Quick Planner**:
  - `Space` / `/`: Build an item production chain (`hmf`, `rip`, `eib`, `rcu`, `bwd`) or add single nodes.
  - `P`: Plan power facilities by gross or net MW/GW across Fuel, Coal, Nuclear, Biomass, Geothermal, and Alien Power Augmenters (+10% / +30% grid boost) with selectable fuel recipe routes.
- **Automatic Splitting**: Overloaded pipes and belts split automatically on auto-build, dividing source machines into parallel lines within configured tier limits.
- **Bidirectional Flow Solver**: Pull, push, pinned machine counts, closed-loop byproduct recycling, splitter modes (Manifold / Even / Overflow), overclocking (`clock^1.321928`), Somersloop amplification, and Mk.1-Mk.6 belt and Mk.1-Mk.2 pipe bottleneck warnings.
- **Themes**: FICSIT Steel, Drafting Paper, and Blueprint.

## Standalone Executable Usage

```bash
./satisplanner --help
```

Flags:
- `--port <number>`: Port to listen on (default `41731`, `0` picks a free port).
- `--host <addr>`: Host interface to bind (default `127.0.0.1`).
- `--app`: Open in a chromeless Chromium/Edge/Chrome app window when available.
- `--no-open`: Start the local server without opening a browser tab.
- `--data-dir <path>`: Custom directory for `plan.json`.
- `--version`: Print version and exit.

Build locally:

```bash
npm ci
npm run standalone:test
npm run standalone:build       # Current OS binary in release/
npm run standalone:build:all   # All 6 targets (linux/windows/darwin, amd64/arm64)
```

## Desktop App Development & Build

Requires Rust, Node.js 22+, and platform WebView dependencies (on Ubuntu: `libwebkit2gtk-4.1-dev libayatana-appindicator3-dev librsvg2-dev libxdo-dev libssl-dev patchelf`).

```bash
npm ci
npm run desktop:test
npm run desktop:dev
npm run desktop:build
```

## Web Development & Deployment

```bash
npm install
npm run dev      # Start local dev server
npm test         # Run unit tests
npm run lint     # Run oxlint
npm run build    # Type-check and build into dist/
```

Deployed via GitHub Actions (`.github/workflows/deploy.yml`) to GitHub Pages at `satisplanner.markmartinez.ca`. Cross-platform standalone binaries and desktop installers are built by `.github/workflows/build-executables.yml`.
