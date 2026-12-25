# Backlog

This document lists work that is known and not done. Each item names where
it came from.

A decision is not a backlog item. It goes in [PLAN.md](PLAN.md). When an
item here is done, delete it, and record in `PLAN.md` anything that was
decided on the way (D8).

On 2026-11-14, the code had no `TODO` or `FIXME` comment. The items below
come from the sources that each one names.

## Encoders

### Send a Kitty image through a file or shared memory

Source: the review by Gemini 3.1 Pro on 2026-10-15 (D10).

The Kitty protocol can read the image from a file (`t=f`), a temporary file
(`t=t`) or shared memory (`t=s`), and not from base64 in the escape
sequence. The encoder then sends a path, and the terminal reads the bytes
directly. This works only when the terminal runs on the same host as the
program, and not over SSH. The encoder must find that out before it uses it.

### Send an image.NRGBA to Kitty as raw pixels

Source: found while writing D14, on 2026-10-15.

An `*image.NRGBA` whose bounds start at the origin holds its pixels in the
form of `RGBAImage`. Kitty can send its `Pix` with `f=32`, with no wrapper
and no PNG. That takes less time and sends more bytes (D14), so it changes
what each caller gets. Ask a maintainer before the default changes.

### Send a large iTerm image through tmux in parts

Source: D20, on 2026-10-20.

tmux drops a sequence over its `input-buffer-size`, which is 1 MiB by
default, so an iTerm image file over about 786 KB does not show in tmux.
iTerm2 3.5 can take a file in parts, with `MultipartFile`, `FilePart` and
`FileEnd`, and each part can have an envelope of its own. Find out which
other terminals that read the iTerm protocol take the parts.

### Keep an iTerm image in place in tmux

Source: D22, on 2026-10-20.

iTerm moves the cursor of the terminal below an image, and tmux does not
know about it, so iTerm images in tmux are drawn on top of each other, as
Kitty images were before D22. iTerm2 has no placeholder cells. iTerm2 3.5
takes `doNotMoveCursor=1`, and the encoder can then write one newline for
each row of cells, from the cell size of D21.

### Find and report the Ghostty fault with placeholder cells

Source: D22, on 2026-10-20.

In tmux, Ghostty 1.3.1 can close after a clear of the terminal, when Kitty
images are drawn with placeholder cells. Before it closes, it logs
`missing image for virtual placement` for each cell and each frame. It is
related to Ghostty discussion 5453
(https://github.com/ghostty-org/ghostty/discussions/5453), which a maintainer
reported for images that are drawn at once, and which is fixed. Find the
smallest steps that make Ghostty close, find out whether eviction or the
clear removes the images, and then file a report with Ghostty.

### Delete the Kitty images of placeholder cells

Source: D22, on 2026-10-20.

Each image that Kitty draws with placeholder cells stays in the memory of
the terminal until the terminal removes it, because nothing deletes it by
its id. This can be a part of the Ghostty fault above. `iv` deletes images
with `a=d`, which tmux drops, because it is not wrapped. The package can
give the id of each image, and a function that deletes it, as
`KittyAnimation.Delete` does for an animation (D25).

### Find out what Kitty does with an animated PNG

Source: the review by Gemini 3.1 Pro on 2026-10-15 (D10).

The review said that Kitty plays an animated PNG that it gets with `f=100`.
This was not tested. If Kitty plays it, `iv` can send the file once and not
each frame.

### Make Sixel faster

Source: `BenchmarkEncode`, on 2026-10-15.

Sixel takes 64 ms for `testdata/photo.jpg`, and Kitty takes 44 ms, on
2026-11-14. Most of the time of Sixel is in the median cut quantizer of
`go-sixel`. The output is written in one call already (D9).

## Detection

### Query the terminal through the passthrough of tmux

Source: D26, on 2026-11-14. Open question 9.

In tmux, `Detect` asks tmux, and finds Kitty by the name of the terminal.
Find out with a test, on tmux 3.8, whether tmux gives the answers of the
outer terminal to the pane when the queries go through the passthrough. Test
it on one host and over SSH, with one client and with two.

### Test Kitty animation and streams in Ghostty and in tmux

Source: D28 and D29, on 2026-11-14.

The tests of `KittyAnimation` and `KittyStream` read the escape sequences,
not what a terminal shows. `iv` played animations and streams in kitty 0.50.0,
and an animation in Ghostty 1.4.0 (iv D42, iv D43). No document records a test
of a stream in Ghostty, or of either one in tmux. Play a stream in Ghostty
1.4.0, and then play an animation and a stream in tmux, in kitty and in
Ghostty. Find out whether the root frame of an animation flickers before its
gap is set, as Gemini warned. Find out whether kitty flickers when a stream
edits the frame that is not shown.

### Find out why an animation plays faster in Ghostty

Source: the `iv` session, on 2026-11-14.

In Ghostty 1.4.0, a maintainer saw `testdata/lottie/rocket.json` of `iv`,
40 frames with `z=16`, play faster as a Kitty animation from `Animate` than
when `iv` draws each frame. The renderer of Ghostty keeps its clock in ms,
and wakes at most every 8 ms, so it does not explain this. Measure the time
of one loop in each case.

### Stop the log of kitty about XTSMGRAPHICS

Source: the `iv` session, on 2026-11-14.

kitty 0.50.0 logs "CSI code S has unsupported start modifier" for each
`Detect`, for the query of the Sixel colors, `CSI ? 1 ; 1 ; 0 S`. It does
no harm, and `Detect` still works. `Detect` can leave the query out when the
answer to the Kitty query comes first, but it sends all the queries in one
write, before any answer.

### Query the terminal on Windows

Source: a test on Windows 11 26H2, on 2026-12-25 (D34).

On Windows, `Detect` reads only the environment, so it does not find Sixel. A
prototype read the answers with `ReadConsoleInputW` and
`ENABLE_VIRTUAL_TERMINAL_INPUT`. A test program played the terminal, so no
real terminal window was tested. The result depends on the console host, which
is the program between `rasterm` and the terminal:

- The host of Windows Terminal 1.24 passes each query to the terminal, and the
  answers come in order. The prototype found Kitty, Sixel, the cell size and
  the keys that came early.
- The host that is part of Windows answers DA1 itself, with no Sixel, and
  drops the Kitty queries. It passes the other queries, and their answers came
  about 20 ms after DA1. `Detect` must wait for them, or the program gets them
  as input. When the terminal does not answer them, that wait takes the whole
  timeout. A terminal that uses this host shows no Kitty and no Sixel to
  `Detect`.

Before this is built, a maintainer must decide if `Detect` reads the
environment on Windows when the answers name no protocol. Without that, a
terminal that the environment names today is no longer found when it uses the
host of Windows.

## Users

### Move the last users to the API of D26

Source: D26, on 2026-11-14.

D26 removed the API of v0.1.23. On 2026-12-25, `iv`, `usql`,
`chromedp/termcast` and `chromedp/examples` require v0.3.1. The state of these
programs is not known, because their repositories are not public under
`kenshaw` or `xo`:

- `chartfmt` took a `TermType`.
- `fv` called `Available` and `Encode`.

Ask a maintainer where they are. The changes are in those repositories, not
here.
