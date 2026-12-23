package engine

import (
	"fmt"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

// Field is one form widget on a page.
type Field struct {
	Page      int        `json:"page"`
	Annot     int        `json:"annot"` // index in the page's annotation list
	Name      string     `json:"name"`
	Label     string     `json:"label,omitempty"`
	Type      string     `json:"type"` // text check radio combo list button signature
	Rect      [4]float64 `json:"rect"`
	Value     string     `json:"value"`
	Checked   bool       `json:"checked,omitempty"`
	Options   []string   `json:"options,omitempty"`
	Selected  int        `json:"selected"`
	ReadOnly  bool       `json:"readOnly,omitempty"`
	Required  bool       `json:"required,omitempty"`
	Multiline bool       `json:"multiline,omitempty"`
	Password  bool       `json:"password,omitempty"`
	FontSize  float64    `json:"fontSize,omitempty"`
}

var fieldTypes = map[enums.FPDF_FORMFIELD_TYPE]string{
	enums.FPDF_FORMFIELD_TYPE_PUSHBUTTON: "button", enums.FPDF_FORMFIELD_TYPE_CHECKBOX: "check",
	enums.FPDF_FORMFIELD_TYPE_RADIOBUTTON: "radio", enums.FPDF_FORMFIELD_TYPE_COMBOBOX: "combo",
	enums.FPDF_FORMFIELD_TYPE_LISTBOX: "list", enums.FPDF_FORMFIELD_TYPE_TEXTFIELD: "text",
	enums.FPDF_FORMFIELD_TYPE_SIGNATURE: "signature",
}

func formEnv(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) (references.FPDF_FORMHANDLE, error) {
	h, err := p.FPDFDOC_InitFormFillEnvironment(&requests.FPDFDOC_InitFormFillEnvironment{Document: doc, FormFillInfo: structs.FPDF_FORMFILLINFO{
		FFI_Invalidate:         func(references.FPDF_PAGE, float64, float64, float64, float64) {},
		FFI_SetCursor:          func(enums.FXCT) {},
		FFI_SetTimer:           func(int, func(int)) int { return 1 },
		FFI_KillTimer:          func(int) {},
		FFI_GetLocalTime:       func() structs.FPDF_SYSTEMTIME { return structs.FPDF_SYSTEMTIME{} },
		FFI_GetPage:            func(references.FPDF_DOCUMENT, int) *references.FPDF_PAGE { return nil },
		FFI_GetCurrentPage:     func(references.FPDF_DOCUMENT) *references.FPDF_PAGE { return nil },
		FFI_GetRotation:        func(references.FPDF_PAGE) enums.FPDF_PAGE_ROTATION { return 0 },
		FFI_ExecuteNamedAction: func(string) {},
		FFI_SetTextFieldFocus:  func(string, bool) {},
		FFI_OnChange:           func() {},
	}})
	if err != nil {
		return "", err
	}
	return h.FormHandle, nil
}

// Fields lists the form widgets of the document.
func (e *Engine) Fields(data []byte) (out []Field, err error) {
	out = []Field{}
	err = e.with(data, "", func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		if t, err := p.FPDF_GetFormType(&requests.FPDF_GetFormType{Document: doc}); err != nil || t.FormType == 0 {
			return nil
		}
		h, err := formEnv(p, doc)
		if err != nil {
			return err
		}
		n, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc})
		if err != nil {
			return err
		}
		for i := 0; i < n.PageCount; i++ {
			fields, err := pageFields(p, doc, h, i)
			if err != nil {
				return err
			}
			out = append(out, fields...)
		}
		return nil
	})
	return
}

func pageFields(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, h references.FPDF_FORMHANDLE, i int) (out []Field, err error) {
	pg, err := p.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: i})
	if err != nil {
		return nil, err
	}
	defer p.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pg.Page})
	pr := requests.Page{ByReference: &pg.Page}
	c, err := p.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: pr})
	if err != nil || c.Count == 0 {
		return nil, nil
	}
	// Checked state is only known once the page has form views.
	if _, err := p.FORM_OnAfterLoadPage(&requests.FORM_OnAfterLoadPage{Page: pr, FormHandle: h}); err != nil {
		return nil, err
	}
	defer p.FORM_OnBeforeClosePage(&requests.FORM_OnBeforeClosePage{Page: pr, FormHandle: h})
	for k := 0; k < c.Count; k++ {
		a, err := p.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: pr, Index: k})
		if err != nil {
			continue
		}
		if f, ok := field(p, h, a.Annotation); ok {
			f.Page, f.Annot = i, k
			out = append(out, f)
		}
		p.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a.Annotation})
	}
	return out, nil
}

func field(p pdfium.Pdfium, h references.FPDF_FORMHANDLE, a references.FPDF_ANNOTATION) (f Field, ok bool) {
	s, err := p.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: a})
	if err != nil || s.Subtype != enums.FPDF_ANNOT_SUBTYPE_WIDGET {
		return f, false
	}
	t, err := p.FPDFAnnot_GetFormFieldType(&requests.FPDFAnnot_GetFormFieldType{FormHandle: h, Annotation: a})
	if err != nil {
		return f, false
	}
	if f.Type = fieldTypes[t.FormFieldType]; f.Type == "" {
		return f, false
	}
	r, err := p.FPDFAnnot_GetRect(&requests.FPDFAnnot_GetRect{Annotation: a})
	if err != nil {
		return f, false
	}
	f.Rect = [4]float64{float64(min(r.Rect.Left, r.Rect.Right)), float64(min(r.Rect.Bottom, r.Rect.Top)), float64(max(r.Rect.Left, r.Rect.Right)), float64(max(r.Rect.Bottom, r.Rect.Top))}
	if x, err := p.FPDFAnnot_GetFormFieldName(&requests.FPDFAnnot_GetFormFieldName{FormHandle: h, Annotation: a}); err == nil {
		f.Name = x.FormFieldName
	}
	if x, err := p.FPDFAnnot_GetFormFieldAlternateName(&requests.FPDFAnnot_GetFormFieldAlternateName{FormHandle: h, Annotation: a}); err == nil {
		f.Label = x.FormFieldAlternateName
	}
	if x, err := p.FPDFAnnot_GetFormFieldValue(&requests.FPDFAnnot_GetFormFieldValue{FormHandle: h, Annotation: a}); err == nil {
		f.Value = x.FormFieldValue
	}
	if x, err := p.FPDFAnnot_GetFormFieldFlags(&requests.FPDFAnnot_GetFormFieldFlags{FormHandle: h, Annotation: a}); err == nil {
		f.ReadOnly = x.Flags&1 != 0
		f.Required = x.Flags&2 != 0
		f.Multiline = f.Type == "text" && x.Flags&(1<<12) != 0
		f.Password = f.Type == "text" && x.Flags&(1<<13) != 0
	}
	if x, err := p.FPDFAnnot_GetFontSize(&requests.FPDFAnnot_GetFontSize{FormHandle: h, Annotation: a}); err == nil {
		f.FontSize = float64(x.FontSize)
	}
	switch f.Type {
	case "check", "radio":
		if x, err := p.FPDFAnnot_IsChecked(&requests.FPDFAnnot_IsChecked{FormHandle: h, Annotation: a}); err == nil {
			f.Checked = x.IsChecked
		}
	case "combo", "list":
		f.Selected = -1
		n, err := p.FPDFAnnot_GetOptionCount(&requests.FPDFAnnot_GetOptionCount{FormHandle: h, Annotation: a})
		if err != nil {
			break
		}
		for i := 0; i < n.OptionCount; i++ {
			l, _ := p.FPDFAnnot_GetOptionLabel(&requests.FPDFAnnot_GetOptionLabel{FormHandle: h, Annotation: a, Index: i})
			lab := ""
			if l != nil {
				lab = l.OptionLabel
			}
			f.Options = append(f.Options, lab)
			if s, err := p.FPDFAnnot_IsOptionSelected(&requests.FPDFAnnot_IsOptionSelected{FormHandle: h, Annotation: a, Index: i}); err == nil && s.IsOptionSelected {
				f.Selected = i
			}
		}
	}
	return f, true
}

// FieldEdit is a new value for one widget.
type FieldEdit struct {
	Page     int    `json:"page"`
	Annot    int    `json:"annot"`
	Value    string `json:"value"`
	Checked  bool   `json:"checked"`
	Selected int    `json:"selected"`
}

// Fill applies form values by driving PDFium's own form filler, which also
// regenerates each field's appearance.
func (e *Engine) Fill(data []byte, edits []FieldEdit) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		h, err := formEnv(p, doc)
		if err != nil {
			return err
		}
		for _, ed := range edits {
			if err := fillOne(p, doc, h, ed); err != nil {
				return err
			}
		}
		return nil
	})
}

func fillOne(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, h references.FPDF_FORMHANDLE, ed FieldEdit) error {
	pg, err := p.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: ed.Page})
	if err != nil {
		return err
	}
	defer p.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: pg.Page})
	pr := requests.Page{ByReference: &pg.Page}
	if _, err := p.FORM_OnAfterLoadPage(&requests.FORM_OnAfterLoadPage{Page: pr, FormHandle: h}); err != nil {
		return err
	}
	defer p.FORM_OnBeforeClosePage(&requests.FORM_OnBeforeClosePage{Page: pr, FormHandle: h})
	a, err := p.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: pr, Index: ed.Annot})
	if err != nil {
		return err
	}
	defer p.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a.Annotation})
	f, ok := field(p, h, a.Annotation)
	if !ok {
		return fmt.Errorf("no form field at that position")
	}
	if f.ReadOnly {
		return fmt.Errorf("field %q is read-only", f.Name)
	}
	cx, cy := (f.Rect[0]+f.Rect[2])/2, (f.Rect[1]+f.Rect[3])/2
	switch f.Type {
	case "check", "radio":
		if f.Checked == ed.Checked {
			return nil
		}
		// PDFium reports "not handled" as an error, so judge by the outcome.
		click := func() {
			p.FORM_OnMouseMove(&requests.FORM_OnMouseMove{FormHandle: h, Page: pr, PageX: cx, PageY: cy})
			p.FORM_OnLButtonDown(&requests.FORM_OnLButtonDown{FormHandle: h, Page: pr, PageX: cx, PageY: cy})
			p.FORM_OnLButtonUp(&requests.FORM_OnLButtonUp{FormHandle: h, Page: pr, PageX: cx, PageY: cy})
		}
		click()
		if now, _ := field(p, h, a.Annotation); now.Checked != ed.Checked {
			return fmt.Errorf("could not change field %q", f.Name)
		}
	case "text":
		if _, err := p.FORM_SetFocusedAnnot(&requests.FORM_SetFocusedAnnot{FormHandle: h, Annotation: a.Annotation}); err != nil {
			return err
		}
		if _, err := p.FORM_SelectAllText(&requests.FORM_SelectAllText{FormHandle: h, Page: pr}); err != nil {
			return err
		}
		if _, err := p.FORM_ReplaceSelection(&requests.FORM_ReplaceSelection{FormHandle: h, Page: pr, Text: ed.Value}); err != nil {
			return err
		}
	case "combo", "list":
		if _, err := p.FORM_SetFocusedAnnot(&requests.FORM_SetFocusedAnnot{FormHandle: h, Annotation: a.Annotation}); err != nil {
			return err
		}
		if _, err := p.FORM_SetIndexSelected(&requests.FORM_SetIndexSelected{FormHandle: h, Page: pr, Index: ed.Selected, Selected: true}); err != nil {
			return err
		}
	default:
		return fmt.Errorf("this kind of field cannot be filled in")
	}
	// Blurring commits the value. It reports an error when nothing had focus.
	p.FORM_ForceToKillFocus(&requests.FORM_ForceToKillFocus{FormHandle: h})
	return nil
}
