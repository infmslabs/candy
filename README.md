# Candy

A fast, concurrent CLI tool for downloading entire websites — pages, assets, and all — into a clean local mirror you can browse offline.

Candy scrapes every `<link>`, `<script>`, `<img>`, `<video>`, favicon, and font reference, rewrites all URLs to relative local paths, and saves them in a flat structure that works instantly with `python -m http.server` or any static file server.

```
$ candy https://example.com

$ cd output/example.com && python -m http.server 3000
```

## Features

- **Single-page** — downloads one page with all its assets
- **Sitemap mode** (`-s`) — discovers routes from `robots.txt` and `sitemap.xml`, follows nested sitemap indexes
- **Recursive crawl** — falls back to link-following when no sitemap exists
- **Concurrent downloads** (`-p`) — configurable worker pool with a tuned HTTP client
- **Design extraction** — generates a `DESIGN.md` from CSS: color palette, typography, spacing, shadows, breakpoints, and a full asset inventory
- **Flat output** — `.html` files and `assets/` directory, all relative-linked
- **Custom output** (`-o`) — save anywhere, auto-creates missing directories

## Install

```bash
go install github.com/infmslabs/candy/cmd/candy@latest
```

Or clone and build:

```bash
git clone https://github.com/infmslabs/candy.git
cd candy
make build
```

Binary lands at `./candy`.

## Usage

```
candy [url] [flags]
```

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--sitemap` | `-s` | `false` | Scan sitemap/robots.txt for all routes |
| `--parallel` | `-p` | `6` | Concurrent download workers |
| `--output` | `-o` | `output/<domain>` | Output directory |
| `--config` | | `.candy.yaml` | Viper config file path |
| `--help` | `-h` | | Show help |

Running `candy` without arguments prints the help screen.

### Examples

```bash
# Single page
candy https://example.com

# Entire site via sitemap with 20 workers
candy -s -p 20 https://example.com

# Save to a custom directory
candy -o ./my-site https://example.com

# Sitemap + crawl fallback if sitemap is unavailable
candy -s -p 10 -o ./local-copy https://example.com
```

## Output structure

```
output/example.com/
├── index.html
├── about.html
├── blog/
│   └── post.html
├── assets/
│   ├── css/
│   │   └── main.abc123.css
│   ├── js/
│   │   └── bundle.xyz789.js
│   ├── images/
│   │   ├── logo.png
│   │   └── hero.webp
│   ├── fonts/
│   │   └── Inter.woff2
│   └── media/
│       └── video-poster.jpg
└── DESIGN.md
```

`DESIGN.md` contains the extracted design system — colors with swatches, font families, spacing scale, border radii, shadows, breakpoints, and a catalog of every downloaded file.

All links between pages and to assets use proper relative paths (`../about.html`, `assets/css/main.css`, etc.), so the mirror works at any URL depth.

## Configuration

Candy uses Viper with flag → env → config file layering.

**Config file** (`.candy.yaml`):

```yaml
parallel: 12
output: ./my-sites
```

**Environment variables** (prefix `CANDY`):

```bash
CANDY_PARALLEL=12
CANDY_OUTPUT=./my-sites
```

## How it works

1. **Fetch** the page (or discover routes via sitemap/robots.txt)
2. **Parse** HTML with goquery, collecting all asset URLs: `<link rel="stylesheet">`, `<script src>`, `<img>`, `<source>`, favicons, `<video>`, `<audio>`
3. **Download** all assets concurrently with a semaphore-gated goroutine pool
4. **Rewrite** the HTML — every asset `src`/`href` and every `<a href>` link gets a computed relative local path
5. **Save** pages as flat `.html` files and assets under `assets/{css,js,images,fonts,media}/`
6. **Generate** `DESIGN.md` by parsing downloaded CSS for color tokens, fonts, spacing, shadows, and breakpoints

## License

MIT
