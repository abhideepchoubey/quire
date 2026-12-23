// Package pdfx edits PDF structure: annotations, encryption, metadata,
// bookmarks, form fields and stream recompression.
package pdfx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/image/draw"
)

// Producer is written to documents that have none.
const Producer = "Quire"

func read(data []byte) (ctx *model.Context, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("damaged document: %v", r)
		}
	}()
	conf := model.NewStatelessConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	conf.PreserveInfoDict = true
	conf.Offline = true
	conf.Optimize, conf.OptimizeBeforeWriting = false, false
	ctx, err = api.ReadContext(context.Background(), bytes.NewReader(data), conf)
	if err != nil {
		return nil, err
	}
	return ctx, ctx.EnsurePageCount()
}

func write(ctx *model.Context) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("damaged document: %v", r)
		}
	}()
	var buf bytes.Buffer
	if err := api.WriteContext(context.Background(), ctx, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Transform reads a document, applies fn and writes it back.
func Transform(data []byte, fn func(*model.Context) error) ([]byte, error) {
	ctx, err := read(data)
	if err != nil {
		return nil, err
	}
	if err := safely(func() error { return fn(ctx) }); err != nil {
		return nil, err
	}
	return write(ctx)
}

func safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("damaged document: %v", r)
		}
	}()
	return fn()
}

func page(ctx *model.Context, i int) (types.Dict, *types.IndirectRef, error) {
	d, ref, _, err := ctx.PageDict(context.Background(), i+1, false)
	if err == nil && (d == nil || ref == nil) {
		err = fmt.Errorf("page %d not found", i+1)
	}
	return d, ref, err
}

func str(s string) types.Object {
	for _, r := range s {
		if r > 126 || r < 32 {
			return types.NewHexLiteral([]byte(types.EncodeUTF16String(s)))
		}
	}
	return types.StringLiteral(strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(s))
}

func nums(v ...float64) types.Array {
	a := make(types.Array, len(v))
	for i, x := range v {
		a[i] = types.Float(float64(int64(x*1000+sign(x)*0.5)) / 1000)
	}
	return a
}

func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

func stream(ctx *model.Context, d types.Dict, content []byte) (*types.IndirectRef, error) {
	sd, err := ctx.NewStreamDictForBuf(content)
	if err != nil {
		return nil, err
	}
	for k, v := range d {
		sd.Dict[k] = v
	}
	if err := sd.Encode(); err != nil {
		return nil, err
	}
	return ctx.IndRefForNewObject(*sd)
}

// Security is what a saved file should be locked with.
type Security struct {
	User  string `json:"user"`  // needed to open
	Owner string `json:"owner"` // needed to change permissions
	Print bool   `json:"print"`
	Copy  bool   `json:"copy"`
	Edit  bool   `json:"edit"`
	Annot bool   `json:"annot"`
}

// Encrypt locks a document with AES-256.
func Encrypt(data []byte, s Security) ([]byte, error) {
	if s.User == "" && s.Owner == "" {
		return data, nil
	}
	if s.Owner == "" {
		s.Owner = s.User
	}
	ctx, err := read(data)
	if err != nil {
		return nil, err
	}
	ctx.Cmd = model.ENCRYPT
	ctx.UserPW, ctx.OwnerPW = s.User, s.Owner
	ctx.EncryptUsingAES, ctx.EncryptKeyLength = true, 256
	p := model.PermissionsNone
	if s.Print {
		p |= model.PermissionPrintRev2 | model.PermissionPrintRev3
	}
	if s.Copy {
		p |= model.PermissionExtract | model.PermissionExtractRev3
	}
	if s.Edit {
		p |= model.PermissionModify | model.PermissionAssembleRev3
	}
	if s.Annot {
		p |= model.PermissionModAnnFillForm | model.PermissionFillRev3
	}
	ctx.Permissions = p
	if len(ctx.ID) == 0 {
		id := types.NewHexLiteral([]byte(fmt.Sprintf("%016x", time.Now().UnixNano())))
		ctx.ID = types.Array{id, id}
	}
	return write(ctx)
}

// Info is the document's descriptive metadata.
type Info struct {
	Title    string `json:"title"`
	Author   string `json:"author"`
	Subject  string `json:"subject"`
	Keywords string `json:"keywords"`
	Creator  string `json:"creator,omitempty"`
	Producer string `json:"producer,omitempty"`
	Version  string `json:"version,omitempty"`
}

// ReadInfo returns metadata.
func ReadInfo(data []byte) (in Info, err error) {
	ctx, err := read(data)
	if err != nil {
		return in, err
	}
	in.Version = ctx.VersionString()
	if ctx.Info == nil {
		return in, nil
	}
	d, err := ctx.DereferenceDict(*ctx.Info)
	if err != nil || d == nil {
		return in, nil
	}
	get := func(k string) string {
		if o, ok := d.Find(k); ok {
			s, _ := ctx.DereferenceText(o)
			return s
		}
		return ""
	}
	in.Title, in.Author, in.Subject, in.Keywords, in.Creator, in.Producer = get("Title"), get("Author"), get("Subject"), get("Keywords"), get("Creator"), get("Producer")
	return in, nil
}

// SetInfo replaces metadata. XMP is dropped because it would contradict it.
func SetInfo(data []byte, in Info) ([]byte, error) {
	return Transform(data, func(ctx *model.Context) error {
		d, err := infoDict(ctx)
		if err != nil {
			return err
		}
		for k, v := range map[string]string{"Title": in.Title, "Author": in.Author, "Subject": in.Subject, "Keywords": in.Keywords} {
			if v == "" {
				d.Delete(k)
			} else {
				d[k] = str(v)
			}
		}
		d["ModDate"] = types.StringLiteral(types.DateString(time.Now()))
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		cat.Delete("Metadata")
		return nil
	})
}

func infoDict(ctx *model.Context) (types.Dict, error) {
	if ctx.Info != nil {
		if d, err := ctx.DereferenceDict(*ctx.Info); err == nil && d != nil {
			return d, nil
		}
	}
	d := types.NewDict()
	d["Producer"] = types.StringLiteral(Producer)
	d["CreationDate"] = types.StringLiteral(types.DateString(time.Now()))
	ref, err := ctx.IndRefForNewObject(d)
	ctx.Info = ref
	return d, err
}

// Sanitize strips metadata, scripts, attachments and other hidden data.
func Sanitize(data []byte) ([]byte, error) {
	return Transform(data, func(ctx *model.Context) error {
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		for _, k := range []string{"Metadata", "OpenAction", "AA", "PieceInfo", "StructTreeRoot", "MarkInfo", "AF", "SpiderInfo"} {
			cat.Delete(k)
		}
		if o, ok := cat.Find("Names"); ok {
			if n, _ := ctx.DereferenceDict(o); n != nil {
				n.Delete("JavaScript")
				n.Delete("EmbeddedFiles")
			}
		}
		for i := 0; i < ctx.PageCount; i++ {
			p, _, err := page(ctx, i)
			if err != nil {
				return err
			}
			for _, k := range []string{"Metadata", "AA", "PieceInfo", "Thumb", "AF", "StructParents"} {
				p.Delete(k)
			}
			if err := eachAnnot(ctx, p, func(d types.Dict) bool {
				st := d.NameEntry("Subtype")
				d.Delete("AA")
				if a, _ := ctx.DereferenceDict(d["A"]); a != nil {
					if s := a.NameEntry("S"); s != nil && (*s == "JavaScript" || *s == "Launch") {
						d.Delete("A")
					}
				}
				return st == nil || *st != "FileAttachment"
			}); err != nil {
				return err
			}
		}
		d, err := infoDict(ctx)
		if err != nil {
			return err
		}
		for k := range d {
			delete(d, k)
		}
		d["Producer"] = types.StringLiteral(Producer)
		return nil
	})
}

// eachAnnot visits annotations, dropping those for which keep returns false.
func eachAnnot(ctx *model.Context, p types.Dict, keep func(types.Dict) bool) error {
	o, ok := p.Find("Annots")
	if !ok {
		return nil
	}
	a, err := ctx.DereferenceArray(o)
	if err != nil || a == nil {
		return nil
	}
	out, changed := types.Array{}, false
	for _, r := range a {
		d, err := ctx.DereferenceDict(r)
		if err != nil || d == nil || keep(d) {
			out = append(out, r)
		} else {
			changed = true
		}
	}
	if changed {
		p["Annots"] = out
	}
	return nil
}

// ScrubPages finishes a redaction: resources the page no longer uses, tagged
// text alternatives and annotations over the areas all have to go too.
func ScrubPages(data []byte, areas map[int][][4]float64) ([]byte, error) {
	return Transform(data, func(ctx *model.Context) error {
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		for _, k := range []string{"StructTreeRoot", "MarkInfo", "Metadata"} {
			cat.Delete(k)
		}
		for i, rs := range areas {
			p, _, err := page(ctx, i)
			if err != nil {
				return err
			}
			for _, k := range []string{"Thumb", "PieceInfo", "Metadata", "StructParents", "B"} {
				p.Delete(k)
			}
			if err := pruneResources(ctx, p, i); err != nil {
				return err
			}
			err = eachAnnot(ctx, p, func(d types.Dict) bool {
				a, err := ctx.DereferenceArray(d["Rect"])
				if err != nil || len(a) != 4 {
					return true
				}
				r, err := ctx.RectForArray(a)
				if err != nil {
					return true
				}
				for _, q := range rs {
					if r.LL.X < q[2] && r.UR.X > q[0] && r.LL.Y < q[3] && r.UR.Y > q[1] {
						return false
					}
				}
				return true
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func pruneResources(ctx *model.Context, p types.Dict, i int) error {
	_, _, inh, err := ctx.PageDict(context.Background(), i+1, false)
	if err != nil {
		return err
	}
	res, err := ctx.DereferenceDict(p["Resources"])
	if err != nil {
		return err
	}
	if res == nil && inh != nil {
		res = inh.Resources
	}
	if res == nil {
		return nil
	}
	content, err := ctx.PageContent(p, i+1)
	if err != nil {
		return fmt.Errorf("read page %d: %w", i+1, err)
	}
	used := map[string]bool{}
	for _, f := range bytes.FieldsFunc(content, func(r rune) bool { return strings.ContainsRune(" \t\r\n\x00\f[]<>()/{}%", r) }) {
		used[string(f)] = true
	}
	out := res.Clone().(types.Dict)
	for _, kind := range []string{"XObject", "Pattern", "Shading", "Properties"} {
		d, err := ctx.DereferenceDict(out[kind])
		if err != nil || d == nil {
			continue
		}
		keep := types.NewDict()
		for k, v := range d {
			if used[k] || used[types.EncodeName(k)] {
				keep[k] = v
			}
		}
		out[kind] = keep
	}
	p["Resources"] = out
	return nil
}

// Bookmark is one outline entry; Page is 0-based, -1 for none.
type Bookmark struct {
	Title string     `json:"title"`
	Page  int        `json:"page"`
	Kids  []Bookmark `json:"kids"`
}

// SetOutline replaces the bookmark tree.
func SetOutline(data []byte, bm []Bookmark) ([]byte, error) {
	return Transform(data, func(ctx *model.Context) error {
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		cat.Delete("Outlines")
		if len(bm) == 0 {
			return nil
		}
		root := types.Dict{"Type": types.Name("Outlines")}
		ref, err := ctx.IndRefForNewObject(root)
		if err != nil {
			return err
		}
		if err := outlineKids(ctx, root, ref, bm, 0); err != nil {
			return err
		}
		cat["Outlines"] = *ref
		return nil
	})
}

func outlineKids(ctx *model.Context, parent types.Dict, pref *types.IndirectRef, bm []Bookmark, depth int) error {
	if depth > 32 {
		return errors.New("bookmarks are nested too deeply")
	}
	var prev types.Dict
	var prevRef *types.IndirectRef
	for _, b := range bm {
		d := types.Dict{"Title": str(b.Title), "Parent": *pref}
		if b.Page >= 0 && b.Page < ctx.PageCount {
			_, pr, err := page(ctx, b.Page)
			if err != nil {
				return err
			}
			d["Dest"] = types.Array{*pr, types.Name("Fit")}
		}
		ref, err := ctx.IndRefForNewObject(d)
		if err != nil {
			return err
		}
		if prev == nil {
			parent["First"] = *ref
		} else {
			prev["Next"], d["Prev"] = *ref, *prevRef
		}
		if len(b.Kids) > 0 {
			if err := outlineKids(ctx, d, ref, b.Kids, depth+1); err != nil {
				return err
			}
		}
		prev, prevRef = d, ref
	}
	if prevRef != nil {
		parent["Last"] = *prevRef
		parent["Count"] = types.Integer(len(bm))
	}
	return nil
}

// NewField describes a form field to add.
type NewField struct {
	Page    int        `json:"page"`
	Type    string     `json:"type"` // text | check | combo
	Name    string     `json:"name"`
	Rect    [4]float64 `json:"rect"`
	Options []string   `json:"options"`
	Multi   bool       `json:"multiline"`
}

// AddField creates an interactive form field.
func AddField(data []byte, f NewField) ([]byte, error) {
	if strings.TrimSpace(f.Name) == "" || strings.Contains(f.Name, ".") {
		return nil, errors.New("give the field a name without dots")
	}
	return Transform(data, func(ctx *model.Context) error {
		p, pref, err := page(ctx, f.Page)
		if err != nil {
			return err
		}
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		form, _ := ctx.DereferenceDict(cat["AcroForm"])
		if form == nil {
			form = types.Dict{"Fields": types.Array{}}
			ref, err := ctx.IndRefForNewObject(form)
			if err != nil {
				return err
			}
			cat["AcroForm"] = *ref
		}
		dr, _ := ctx.DereferenceDict(form["DR"])
		if dr == nil {
			dr = types.NewDict()
			form["DR"] = dr
		}
		fonts, _ := ctx.DereferenceDict(dr["Font"])
		if fonts == nil {
			fonts = types.NewDict()
			dr["Font"] = fonts
		}
		if _, ok := fonts.Find("Helv"); !ok {
			fonts["Helv"] = types.Dict{"Type": types.Name("Font"), "Subtype": types.Name("Type1"), "BaseFont": types.Name("Helvetica"), "Encoding": types.Name("WinAnsiEncoding")}
		}
		if _, ok := form.Find("DA"); !ok {
			form["DA"] = types.StringLiteral("/Helv 0 Tf 0 g")
		}
		form["NeedAppearances"] = types.Boolean(true)
		fields, _ := ctx.DereferenceArray(form["Fields"])
		for _, o := range fields {
			if d, _ := ctx.DereferenceDict(o); d != nil {
				if t, _ := ctx.DereferenceText(d["T"]); t == f.Name {
					return fmt.Errorf("a field named %q already exists", f.Name)
				}
			}
		}
		w, h := f.Rect[2]-f.Rect[0], f.Rect[3]-f.Rect[1]
		d := types.Dict{
			"Type": types.Name("Annot"), "Subtype": types.Name("Widget"), "Rect": nums(f.Rect[:]...), "F": types.Integer(4),
			"T": str(f.Name), "P": *pref, "DA": types.StringLiteral("/Helv 0 Tf 0 g"),
			"MK": types.Dict{"BC": nums(0.45, 0.5, 0.52), "BG": nums(1, 1, 1)},
			"BS": types.Dict{"W": types.Integer(1), "S": types.Name("S")},
		}
		box := fmt.Sprintf("1 g 0.45 0.5 0.52 RG 1 w 0.5 0.5 %.2f %.2f re B\n", w-1, h-1)
		ap := func(body string) (types.Object, error) {
			r, err := stream(ctx, types.Dict{"Type": types.Name("XObject"), "Subtype": types.Name("Form"), "BBox": nums(0, 0, w, h), "Resources": types.Dict{}}, []byte(body))
			if err != nil {
				return nil, err
			}
			return *r, nil
		}
		blank, err := ap(box)
		if err != nil {
			return err
		}
		switch f.Type {
		case "text", "combo":
			d["FT"], d["V"] = types.Name("Tx"), types.StringLiteral("")
			d["AP"] = types.Dict{"N": blank}
			if f.Multi {
				d["Ff"] = types.Integer(1 << 12)
				d["DA"] = types.StringLiteral("/Helv 11 Tf 0 g")
			}
			if f.Type == "combo" {
				if len(f.Options) == 0 {
					return errors.New("add at least one option")
				}
				d["FT"], d["Ff"] = types.Name("Ch"), types.Integer(1<<17)
				opt := types.Array{}
				for _, o := range f.Options {
					opt = append(opt, str(o))
				}
				d["Opt"], d["V"] = opt, str(f.Options[0])
			}
		case "check":
			on, err := ap(box + fmt.Sprintf("0.1 0.13 0.14 RG %.2f w 1 J 1 j %.2f %.2f m %.2f %.2f l %.2f %.2f l S\n", max(1, h*0.1), w*0.22, h*0.52, w*0.42, h*0.28, w*0.78, h*0.74))
			if err != nil {
				return err
			}
			d["FT"], d["V"], d["AS"] = types.Name("Btn"), types.Name("Off"), types.Name("Off")
			d["AP"] = types.Dict{"N": types.Dict{"Yes": on, "Off": blank}}
			d["MK"].(types.Dict)["CA"] = types.StringLiteral("4")
		default:
			return errors.New("unknown field type")
		}
		ref, err := ctx.IndRefForNewObject(d)
		if err != nil {
			return err
		}
		form["Fields"] = append(fields, *ref)
		an, _ := ctx.DereferenceArray(p["Annots"])
		p["Annots"] = append(append(types.Array{}, an...), *ref)
		return nil
	})
}

// RemoveWidget deletes a form field widget by its position on the page.
func RemoveWidget(data []byte, pg, index int) ([]byte, error) {
	return Transform(data, func(ctx *model.Context) error {
		p, _, err := page(ctx, pg)
		if err != nil {
			return err
		}
		a, err := ctx.DereferenceArray(p["Annots"])
		if err != nil || index < 0 || index >= len(a) {
			return errors.New("field not found")
		}
		gone := a[index]
		p["Annots"] = append(append(types.Array{}, a[:index]...), a[index+1:]...)
		cat, err := ctx.Catalog()
		if err != nil {
			return err
		}
		form, _ := ctx.DereferenceDict(cat["AcroForm"])
		if form == nil {
			return nil
		}
		drop := func(d types.Dict, key string) int {
			fs, _ := ctx.DereferenceArray(d[key])
			out := types.Array{}
			for _, o := range fs {
				if o != gone {
					out = append(out, o)
				}
			}
			if len(out) != len(fs) {
				d[key] = out
			}
			return len(out)
		}
		drop(form, "Fields")
		if d, _ := ctx.DereferenceDict(gone); d != nil {
			if parent, _ := ctx.DereferenceDict(d["Parent"]); parent != nil {
				if drop(parent, "Kids") == 0 {
					gone = d["Parent"]
					drop(form, "Fields")
				}
			}
		}
		return nil
	})
}

// Compress recompresses photographs, limiting their longest side to maxPx.
func Compress(data []byte, maxPx, quality int) ([]byte, int, error) {
	n := 0
	out, err := Transform(data, func(ctx *model.Context) error {
		for _, e := range ctx.Table {
			if e == nil || e.Free {
				continue
			}
			sd, ok := e.Object.(types.StreamDict)
			if !ok || !sd.Image() {
				continue
			}
			if b, w, h, gray := recompress(ctx, &sd, maxPx, quality); b != nil {
				sd.Raw, sd.Content = b, nil
				l := int64(len(b))
				sd.StreamLength, sd.StreamLengthObjNr = &l, nil
				sd.FilterPipeline = []types.PDFFilter{{Name: "DCTDecode"}}
				sd.Dict["Filter"], sd.Dict["Length"] = types.Name("DCTDecode"), types.Integer(l)
				sd.Dict["Width"], sd.Dict["Height"], sd.Dict["BitsPerComponent"] = types.Integer(w), types.Integer(h), types.Integer(8)
				cs := "DeviceRGB"
				if gray {
					cs = "DeviceGray"
				}
				sd.Dict["ColorSpace"] = types.Name(cs)
				sd.Dict.Delete("DecodeParms")
				e.Object = sd
				n++
			}
		}
		return nil
	})
	return out, n, err
}

func recompress(ctx *model.Context, sd *types.StreamDict, maxPx, q int) (out []byte, w, h int, gray bool) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	for _, k := range []string{"Mask", "Decode", "ImageMask"} {
		if _, ok := sd.Find(k); ok {
			return
		}
	}
	wp, hp := sd.IntEntry("Width"), sd.IntEntry("Height")
	if wp == nil || hp == nil || *wp < 1 || *hp < 1 || *wp**hp > 100e6 || len(sd.Raw) < 8<<10 {
		return
	}
	var img image.Image
	last := ""
	if n := len(sd.FilterPipeline); n > 0 {
		last = sd.FilterPipeline[n-1].Name
	}
	switch last {
	case "DCTDecode":
		raw := sd.Raw
		if len(sd.FilterPipeline) > 1 { // e.g. ASCII85 around the JPEG
			if sd.Decode() != nil {
				return
			}
			raw = sd.Content
		}
		m, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return
		}
		if _, cmyk := m.(*image.CMYK); cmyk {
			return
		}
		_, gray = m.(*image.Gray)
		img = m
	case "FlateDecode", "LZWDecode":
		if b := sd.IntEntry("BitsPerComponent"); b == nil || *b != 8 {
			return
		}
		n := components(ctx, sd.Dict["ColorSpace"])
		if n == 0 || sd.Decode() != nil || len(sd.Content) < *wp**hp*n {
			return
		}
		r := image.Rect(0, 0, *wp, *hp)
		if n == 1 {
			gray = true
			img = &image.Gray{Pix: sd.Content, Stride: *wp, Rect: r}
		} else {
			m := image.NewRGBA(r)
			for i, j := 0, 0; j < len(m.Pix); i, j = i+3, j+4 {
				m.Pix[j], m.Pix[j+1], m.Pix[j+2], m.Pix[j+3] = sd.Content[i], sd.Content[i+1], sd.Content[i+2], 255
			}
			img = m
		}
	default:
		return
	}
	w, h = img.Bounds().Dx(), img.Bounds().Dy()
	if k := float64(maxPx) / float64(max(w, h)); k < 1 {
		w, h = max(1, int(float64(w)*k)), max(1, int(float64(h)*k))
		var dst draw.Image = image.NewRGBA(image.Rect(0, 0, w, h))
		if gray {
			dst = image.NewGray(image.Rect(0, 0, w, h))
		}
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}) != nil || buf.Len() >= len(sd.Raw) {
		return nil, 0, 0, false
	}
	return buf.Bytes(), w, h, gray
}

func components(ctx *model.Context, o types.Object) int {
	o, err := ctx.Dereference(o)
	if err != nil {
		return 0
	}
	switch v := o.(type) {
	case types.Name:
		return map[string]int{"DeviceRGB": 3, "DeviceGray": 1}[v.Value()]
	case types.Array:
		if len(v) == 2 {
			if n, _ := v[0].(types.Name); n == "ICCBased" {
				if sd, _, err := ctx.DereferenceStreamDict(v[1]); err == nil && sd != nil {
					if c := sd.IntEntry("N"); c != nil && (*c == 1 || *c == 3) {
						return *c
					}
				}
			}
		}
	}
	return 0
}
