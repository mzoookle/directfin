# Directfin brand guidelines

**Less server. More media.**

Directfin is a minimal, direct-play, self-hosted media server written in Go. The fin/play mark and speed trails communicate direct playback and low overhead. The approved boards in the project are design concepts; the production vector artwork is a clean redraw of that direction, not a crop or pixel-perfect tracing.

## Assets

All assets are in [`assets/branding/`](../assets/branding/). SVG files are the scalable master artwork; PNG files are convenient exports. The wordmark lettering is converted to paths so consumers do not need a font file.

| Asset | Use |
|---|---|
| `logo-horizontal-dark.svg` / `.png` | Full logo with tagline on dark backgrounds |
| `logo-horizontal-light.svg` / `.png` | Full logo with tagline on light backgrounds |
| `logo-stacked-dark.svg` / `.png` | Compact vertical logo on dark backgrounds |
| `logo-stacked-light.svg` / `.png` | Compact vertical logo on light backgrounds |
| `wordmark-dark.svg` / `.png` | Horizontal logo without tagline, dark backgrounds |
| `wordmark-light.svg` / `.png` | Horizontal logo without tagline, light backgrounds |
| `fin-mark.svg` / `.png` | Standalone symbol |
| `app-icon.svg` / `.png` | Square application icon, 512 px PNG |
| `icon-{16,32,48,64,128,192,256}.png` | Smaller icon exports |
| `favicon.svg`, `favicon.ico` | Browser icons; ICO contains 16/32/48/64 px sizes |
| `github-social-preview.svg` / `.png` | Repository social card, 1280 × 640 px |
| `brand-identity-concept.png` | Approved identity concept board |
| `web-experience-concept.png` | Approved web experience concept board |

## Palette

| Color | Value |
|---|---|
| Deep navy | `#0B1224` |
| Electric blue | `#2563FF` |
| Aqua cyan | `#06D6D4` |
| Slate | `#64748B` |
| White | `#FFFFFF` |
| Secondary text on navy | `#B8D9ED` |
| Darker cyan for light backgrounds | `#087DA7` |

Keep the mark's aspect ratio and clear space around it. Use the appropriate wordmark for the background. Don't rotate the fin, stretch the wordmark, or place it on busy imagery. At small icon sizes use the square app icon, not the full logo. Use Inter or a comparable modern sans serif in marketing materials; the browser uses the system font stack and does not load remote fonts. No fonts are distributed with the repository.

## Embedded web interface

`internal/api/web/logo.svg` and `favicon.svg` are embedded into the Go executable. They are served from `/browse/logo.svg` and `/browse/favicon.svg`. The Cast controller uses an inline fin symbol to avoid local subresource requests under its isolated scheme-upgrade policy. The approved web concept is aspirational: watch history, watchlists, playlists, queues and persistent player bars are not shipping features. No frontend framework, build pipeline or new runtime dependency is required.

## Project identity

Project, binary and image name: `directfin`. Display name: `Directfin`. Independent project, not affiliated with Jellyfin, Plex, Emby, Subsonic or ARVIO. Name and trademark clearance have not been performed. The repository's code and artwork licensing still needs to be finalized before public distribution.

For GitHub, use `github-social-preview.png` under repository Settings → General → Social preview (menu labels can vary). The concept boards are already linked from the README using relative repository paths.

## Name and branding policy

The software license does not grant endorsement or trademark rights. Use the name and artwork for truthful references and compatibility statements. Clearly distinguish unofficial forks and distributions from official releases; do not imply endorsement. This policy does not restrict rights granted by the AGPL or applicable law, including distribution of covered source and assets. No trademark registration is asserted.
