# The heroes of the two halves

The site has a landing each for Weft, the frontend (`/weft`), and Warp, the backend (`/warp`). Each is the home page's hero with its own picture where the home page has the weave (`../hero-2026-11-23/`): the same scene, with one kind of thread.

The owner asked for them on 2026-12-02 ("one for weft one for warp one with both like it is, and we use same size same position"); Codex made them from the weave, in two pairs, and the owner chose:

| Page | Source | What it shows |
| --- | --- | --- |
| `/` | `../hero-2026-11-23/weave-source.png` | Both: saffron weft woven through navy warp |
| `/weft` | `weft-source-b.png` (pair B, open) | The saffron weft alone, in bands of three strings as the weave has them |
| `/warp` | `warp-source.png` (pair A, dense) | The navy warp alone, held on its pegs |

`weft-source.png` and `warp-source-b.png` are the pair not chosen, kept for a second look. All four are 1024 × 1024, opaque.

## Same size, same position

The page's CSS places and fades every one of the three with the weave's own rules (`.landing-hero__ground::after` in `site-src/styles/landing.css`). `site-src/styles/sections.css` sets only `background-image` for `/weft` and `/warp`, which `TestSectionLandings` holds it to. So the pictures themselves must agree: Codex compared 21 peg caps in each with the weave's (median 0 to 1 px apart, at most 2.24 px), and the ground at the upper left is within three levels of the weave's on each channel.

## The served files

Each at most 60 KB (`landingImageLimit` in `site-src/landing_test.go`), at the weave's two widths.

| File | Bytes |
| --- | --- |
| `site-src/images/weft-1024.avif` | 30,363 |
| `site-src/images/weft-1024.webp` | 55,346 |
| `site-src/images/weft-640.avif` | 21,130 |
| `site-src/images/weft-640.webp` | 41,330 |
| `site-src/images/warp-1024.avif` | 16,012 |
| `site-src/images/warp-1024.webp` | 22,338 |
| `site-src/images/warp-640.avif` | 8,991 |
| `site-src/images/warp-640.webp` | 16,926 |

## Remaking the files

With ffmpeg 8.1, avifenc 1.3.0 (libaom 3.13.1) and cwebp 1.6.0, from the repository's root, these make the same bytes. They are the weave's commands, with its qualities:

```sh
d=docs/design/hero-2026-12-02
tmp=$(mktemp -d)
for pair in weft:weft-source-b.png warp:warp-source.png; do
	n=${pair%%:*}
	src=$d/${pair#*:}
	ffmpeg -loglevel error -y -i $src -vf "format=rgb24" $tmp/$n-1024.png
	ffmpeg -loglevel error -y -i $src -vf "scale=640:640:flags=lanczos,format=rgb24" $tmp/$n-640.png
	avifenc -q 35 -s 2 -y 420 -j all $tmp/$n-1024.png site-src/images/$n-1024.avif
	cwebp -quiet -q 22 -m 6 -sharp_yuv -af $tmp/$n-1024.png -o site-src/images/$n-1024.webp
	avifenc -q 40 -s 2 -y 420 -j all $tmp/$n-640.png site-src/images/$n-640.avif
	cwebp -quiet -q 40 -m 6 -sharp_yuv -af $tmp/$n-640.png -o site-src/images/$n-640.webp
done
```
