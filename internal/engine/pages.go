package engine

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // decoder
	"sort"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

// Rotate turns pages clockwise by deg (a multiple of 90).
func (e *Engine) Rotate(data []byte, pages []int, deg int) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		for _, i := range pages {
			r, err := p.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: pageAt(doc, i)})
			if err != nil {
				return err
			}
			n := ((int(r.PageRotation)+deg/90)%4 + 4) % 4
			if _, err := p.FPDFPage_SetRotation(&requests.FPDFPage_SetRotation{Page: pageAt(doc, i), Rotate: enums.FPDF_PAGE_ROTATION(n)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeletePages removes pages.
func (e *Engine) DeletePages(data []byte, pages []int) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		s := append([]int(nil), pages...)
		sort.Sort(sort.Reverse(sort.IntSlice(s)))
		for _, i := range s {
			if _, err := p.FPDFPage_Delete(&requests.FPDFPage_Delete{Document: doc, PageIndex: i}); err != nil {
				return err
			}
		}
		return nil
	})
}

// MovePages moves pages so that the first of them lands at index to of the
// resulting document.
func (e *Engine) MovePages(data []byte, pages []int, to int) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		_, err := p.FPDF_MovePages(&requests.FPDF_MovePages{Document: doc, PageIndices: pages, DestPageIndex: to})
		return err
	})
}

// InsertBlank adds an empty page at index at.
func (e *Engine) InsertBlank(data []byte, at int, w, h float64) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pg, err := p.FPDFPage_New(&requests.FPDFPage_New{Document: doc, PageIndex: at, Width: w, Height: h})
		if err != nil {
			return err
		}
		_, err = p.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pg.Page})
		return err
	})
}

// Import copies pages of src (nil means all) into data at index at.
// A nil data starts a new document.
func (e *Engine) Import(data, src []byte, pages []int, at int) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		s, err := p.OpenDocument(&requests.OpenDocument{FileReader: bytes.NewReader(src), FileReaderSize: int64(len(src))})
		if err != nil {
			return openErr(err)
		}
		defer p.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: s.Document})
		_, err = p.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{Source: s.Document, Destination: doc, PageIndices: pages, Index: at})
		return err
	})
}

// Merge joins documents in order.
func (e *Engine) Merge(docs [][]byte) (out []byte, err error) {
	return e.edit(nil, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		at := 0
		for k := range docs {
			s, err := p.OpenDocument(&requests.OpenDocument{FileReader: bytes.NewReader(docs[k]), FileReaderSize: int64(len(docs[k]))})
			if err != nil {
				return openErr(err)
			}
			n, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: s.Document})
			if err == nil {
				_, err = p.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{Source: s.Document, Destination: doc, Index: at})
			}
			if err != nil {
				return fmt.Errorf("file %d: %w", k+1, err)
			}
			at += n.PageCount
			p.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: s.Document})
		}
		return nil
	})
}

// Crop sets the visible area (user space) of pages.
func (e *Engine) Crop(data []byte, pages []int, box [4]float64) ([]byte, error) {
	if box[2]-box[0] < 10 || box[3]-box[1] < 10 {
		return nil, errors.New("crop area is too small")
	}
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		for _, i := range pages {
			if _, err := p.FPDFPage_SetCropBox(&requests.FPDFPage_SetCropBox{Page: pageAt(doc, i),
				Left: float32(box[0]), Bottom: float32(box[1]), Right: float32(box[2]), Top: float32(box[3])}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Flatten merges annotations and form fields into page content.
func (e *Engine) Flatten(data []byte) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		n, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc})
		if err != nil {
			return err
		}
		for i := 0; i < n.PageCount; i++ {
			if _, err := p.FPDFPage_Flatten(&requests.FPDFPage_Flatten{Page: pageAt(doc, i), Usage: requests.FPDFPage_FlattenUsageNormalDisplay}); err != nil {
				return err
			}
		}
		return nil
	})
}

// JPEG re-encodes any supported image as an opaque JPEG.
func JPEG(b []byte, quality int) ([]byte, image.Point, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, image.Point{}, fmt.Errorf("unsupported image: %w", err)
	}
	if cfg.Width*cfg.Height > 120e6 {
		return nil, image.Point{}, errors.New("image is too large")
	}
	img, kind, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, image.Point{}, err
	}
	sz := img.Bounds().Size()
	if kind == "jpeg" && quality == 0 {
		if _, cmyk := img.(*image.CMYK); !cmyk {
			return b, sz, nil
		}
	}
	if quality == 0 {
		quality = 92
	}
	out, err := encodeJPEG(img, quality)
	return out, sz, err
}

func encodeJPEG(img image.Image, q int) ([]byte, error) {
	dst := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q})
	return buf.Bytes(), err
}

// ImagesToPDF makes one page per image, fitted to A4 in the image's orientation.
func (e *Engine) ImagesToPDF(imgs [][]byte) ([]byte, error) {
	return e.edit(nil, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		for i, b := range imgs {
			j, sz, err := JPEG(b, 0)
			if err != nil {
				return fmt.Errorf("image %d: %w", i+1, err)
			}
			w, h := 595.28, 841.89
			if sz.X > sz.Y {
				w, h = h, w
			}
			k := min(w/float64(sz.X), h/float64(sz.Y))
			w, h = float64(sz.X)*k, float64(sz.Y)*k
			pg, err := p.FPDFPage_New(&requests.FPDFPage_New{Document: doc, PageIndex: i, Width: w, Height: h})
			if err != nil {
				return err
			}
			pr := requests.Page{ByReference: &pg.Page}
			if err := placeJPEG(p, doc, pr, j, structs.FPDF_FS_MATRIX{A: float32(w), D: float32(h)}); err != nil {
				return err
			}
			if err := commit(p, pr); err != nil {
				return err
			}
			p.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pg.Page})
		}
		return nil
	})
}

func placeJPEG(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, pr requests.Page, j []byte, m structs.FPDF_FS_MATRIX) error {
	o, err := p.FPDFPageObj_NewImageObj(&requests.FPDFPageObj_NewImageObj{Document: doc})
	if err != nil {
		return err
	}
	if _, err := p.FPDFImageObj_LoadJpegFileInline(&requests.FPDFImageObj_LoadJpegFileInline{ImageObject: o.PageObject, FileData: j}); err != nil {
		return err
	}
	if _, err := p.FPDFPageObj_SetMatrix(&requests.FPDFPageObj_SetMatrix{PageObject: o.PageObject, Transform: m}); err != nil {
		return err
	}
	_, err = p.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: pr, PageObject: o.PageObject})
	return err
}

func commit(p pdfium.Pdfium, pr requests.Page) error {
	_, err := p.FPDFPage_GenerateContent(&requests.FPDFPage_GenerateContent{Page: pr})
	return err
}

// Outline reads the bookmark tree.
func (e *Engine) Outline(key string, data []byte) (out []Outline, err error) {
	out = []Outline{}
	err = e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		b, err := p.GetBookmarks(&requests.GetBookmarks{Document: doc})
		if err != nil {
			return nil // a damaged outline should not block the document
		}
		out = outline(p, doc, b)
		return nil
	})
	return
}

// Links lists existing links on a page.
func (e *Engine) Links(key string, data []byte, page int) (out []Link, err error) {
	out = []Link{}
	err = e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pos := 0
		for guard := 0; guard < 5000; guard++ {
			l, err := p.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: pageAt(doc, page), StartPos: pos})
			if err != nil || l.Link == nil || l.NextStartPos == nil {
				return nil
			}
			pos = *l.NextStartPos
			r, err := p.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: *l.Link})
			if err != nil || r.Rect == nil {
				continue
			}
			k := Link{Rect: [4]float64{float64(r.Rect.Left), float64(r.Rect.Bottom), float64(r.Rect.Right), float64(r.Rect.Top)}, Page: -1}
			if d, err := p.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: doc, Link: *l.Link}); err == nil && d.Dest != nil {
				if x, err := p.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: doc, Dest: *d.Dest}); err == nil {
					k.Page = x.Index
				}
			} else if a, err := p.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: *l.Link}); err == nil && a.Action != nil {
				if u, err := p.FPDFAction_GetURIPath(&requests.FPDFAction_GetURIPath{Document: doc, Action: *a.Action}); err == nil && u.URIPath != nil {
					k.URI = *u.URIPath
				}
			}
			if k.URI != "" || k.Page >= 0 {
				out = append(out, k)
			}
		}
		return nil
	})
	return
}
