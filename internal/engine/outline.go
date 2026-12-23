package engine

import (
	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/responses"
)

func outline(_ pdfium.Pdfium, _ references.FPDF_DOCUMENT, b *responses.GetBookmarks) []Outline {
	var walk func(in []responses.GetBookmarksBookmark, depth int) []Outline
	walk = func(in []responses.GetBookmarksBookmark, depth int) []Outline {
		out := []Outline{}
		if depth > 32 {
			return out
		}
		for _, x := range in {
			o := Outline{Title: x.Title, Page: -1}
			if x.DestInfo != nil {
				o.Page = x.DestInfo.PageIndex
			} else if x.ActionInfo != nil && x.ActionInfo.DestInfo != nil {
				o.Page = x.ActionInfo.DestInfo.PageIndex
			}
			o.Kids = walk(x.Children, depth+1)
			out = append(out, o)
		}
		return out
	}
	return walk(b.Bookmarks, 0)
}
