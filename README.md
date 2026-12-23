# Quire

A PDF editor for Linux. Mark up, sign, fill in, edit, lock and convert PDFs. Documents never leave your computer.

![Quire with a marked-up contract](packaging/screenshot.png)

## Install

```bash
curl -fsSL https://github.com/abhideepchoubey/quire/releases/latest/download/install.sh | sh
```

No root needed: it installs to `~/.local` and adds Quire to your applications menu. It needs a 64-bit Intel/AMD or ARM computer and a glibc based distribution (Ubuntu, Debian, Fedora, Arch, openSUSE and most others).

Optional system packages:

| For | Debian, Ubuntu | Without it |
| --- | --- | --- |
| Native window | `libwebkit2gtk-4.1-0` (usually present) | Opens in a browser window |
| Text recognition | `tesseract-ocr` | Scans stay pictures |
| Printing | `cups-client` | No printing |

Uninstall:

```bash
curl -fsSL https://github.com/abhideepchoubey/quire/releases/latest/download/install.sh | sh -s -- --uninstall
```

## What it does

- **Comment**: highlight, underline, strike through, squiggle, pen, pencil, marker, eraser, text, notes, stamps, shapes, arrows
- **Edit**: change text and pictures on the page, add text, pictures and links, crop, watermark, page and Bates numbers
- **Pages**: reorder, rotate, insert, duplicate, delete, extract, split, combine
- **Forms**: fill in, or add text fields, checkboxes and dropdowns
- **Sign**: drawn, typed or scanned signatures, and certificate signatures with your own or an imported digital ID (.p12, .pfx)
- **Protect**: AES-256 passwords and permissions, unlocking, true redaction, removal of hidden information
- **Convert**: export to Word, PNG, JPEG or text, recognise text in scans, shrink, flatten

## Limits

- Page text is edited line by line; paragraphs do not reflow. Edited lines are set in Liberation Sans, Serif or Mono, so other typefaces change slightly.
- Word export keeps text and basic styling, not layout or pictures.
- A digital ID made in Quire is self-issued. Other people's readers show it as unverified until they trust it. For automatic trust, import an ID from a certificate authority.


## Development

Go for the engine, server and window; plain HTML, CSS and JavaScript in `web/` for the interface, embedded in the binary. PDFium runs as WebAssembly, so no C compiler is needed.

```bash
go run ./cmd/quire file.pdf
```

```bash
go test ./...
```

```bash
packaging/build.sh v1.0.0 abhideepchoubey/quire
```

Pushing a tag such as `v1.0.0` to GitHub builds and publishes a release, including the install script.

MIT licensed. See `THIRD_PARTY_LICENSES` for the components inside.
