//go:build pdfium

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	r "github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

func init() { inventoryReader = readInventory }

// Share compiled code, never a document or guest heap across invocations.
var readerPool = sync.OnceValues(func() (pdfium.Pool, error) {
	return webassembly.Init(webassembly.Config{
		MaxTotal: 1, MaxIdle: 1, FSConfig: wazero.NewFSConfig(), Stdout: io.Discard, Stderr: io.Discard,
		RuntimeConfig: wazero.NewRuntimeConfigCompiler().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithMemoryLimitPages(2048).WithCloseOnContextDone(true),
	})
})

var errInventory = errors.New("incomplete PDFium inventory")

func readInventory(ctx context.Context, data []byte) (pages []sourcePage, err error) {
	defer func() {
		if recover() != nil || err != nil {
			pages = nil
			err = errInventory
		}
	}()
	if ctx.Err() != nil || len(data) == 0 || len(data) > 32<<20 {
		return nil, errInventory
	}
	pool, err := readerPool()
	if err != nil {
		return nil, err
	}
	// Compilation of the embedded module is synchronous and independent of
	// untrusted input. It consumes the enclosing extraction budget. Limit the
	// guest separately, checking the parent again before opening the PDF.
	if ctx.Err() != nil {
		return nil, errInventory
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	inst, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, err
	}
	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(killed); _ = inst.Kill() })
	defer func() {
		if !stop() {
			<-killed
			err = errInventory
			return
		}
		if inst.Close() != nil || ctx.Err() != nil {
			err = errInventory
		}
	}()
	doc, err := inst.OpenDocument(&r.OpenDocument{File: &data})
	if err != nil {
		return nil, err
	}
	// Closing the instance releases all open handles, including on an error.
	n, err := inst.FPDF_GetPageCount(&r.FPDF_GetPageCount{Document: doc.Document})
	if err != nil || n.PageCount < 1 || n.PageCount > 256 {
		return nil, errInventory
	}
	attachments, err := inst.FPDFDoc_GetAttachmentCount(&r.FPDFDoc_GetAttachmentCount{Document: doc.Document})
	if err != nil || attachments.AttachmentCount != 0 {
		return nil, errInventory
	}
	remaining := 2_000_000
	for i := 0; i < n.PageCount; i++ {
		if ctx.Err() != nil {
			return nil, errInventory
		}
		page := r.Page{ByIndex: &r.PageByIndex{Index: i, Document: doc.Document}}
		p, err := readSourcePage(inst, page)
		if err != nil {
			return nil, err
		}
		remaining -= len(p.text)
		if remaining < 0 {
			return nil, errInventory
		}
		pages = append(pages, p)
	}
	_, err = inst.FPDF_CloseDocument(&r.FPDF_CloseDocument{Document: doc.Document})
	return pages, err
}

func readSourcePage(inst pdfium.Pdfium, page r.Page) (sourcePage, error) {
	var p sourcePage
	tp, err := inst.FPDFText_LoadPage(&r.FPDFText_LoadPage{Page: page})
	if err != nil {
		return p, err
	}
	count, err := inst.FPDFText_CountChars(&r.FPDFText_CountChars{TextPage: tp.TextPage})
	if err != nil || count.Count < 0 || count.Count > 100000 {
		return p, errInventory
	}
	var dateBottom float64
	if count.Count > 0 {
		raw, err := inst.FPDFText_GetText(&r.FPDFText_GetText{TextPage: tp.TextPage, Count: count.Count})
		if err != nil {
			return p, err
		}
		p.text = canonicalQuote(raw.Text)
		p.visual = utf8.RuneCountInString(raw.Text) != count.Count
		// Only a unique closing formula after the result can bound a footer.
		if dates := deliberatedOn.FindAllStringIndex(raw.Text, 2); !p.visual && len(dates) == 1 && voteEnd.MatchString(raw.Text[:dates[0][0]]) {
			b, e := inst.FPDFText_GetCharBox(&r.FPDFText_GetCharBox{TextPage: tp.TextPage, Index: utf8.RuneCountInString(raw.Text[:dates[0][0]])})
			if e == nil && b.Top > b.Bottom {
				dateBottom = b.Bottom
			}
		}
		p.vote = readVote(raw.Text, func(offset int) (float64, float64, bool) {
			if p.visual {
				return 0, 0, false
			}
			b, e := inst.FPDFText_GetCharBox(&r.FPDFText_GetCharBox{TextPage: tp.TextPage, Index: utf8.RuneCountInString(raw.Text[:offset])})
			if e != nil || b.Left >= b.Right || b.Bottom >= b.Top {
				return 0, 0, false
			}
			return b.Left, (b.Top + b.Bottom) / 2, true
		})
	}
	if p.text == "" {
		p.visual = true
	}
	annotations, e := inst.FPDFPage_GetAnnotCount(&r.FPDFPage_GetAnnotCount{Page: page})
	if e != nil {
		return p, errInventory
	}
	if annotations.Count != 0 {
		p.visual = true
	}
	n, err := inst.FPDFPage_CountObjects(&r.FPDFPage_CountObjects{Page: page})
	if err != nil || n.Count < 0 {
		return p, errInventory
	}
	if n.Count > 1500 {
		p.visual = true
	}
	for i := 0; i < n.Count && !p.visual; i++ {
		obj, err := inst.FPDFPage_GetObject(&r.FPDFPage_GetObject{Page: page, Index: i})
		if err != nil {
			return p, err
		}
		kind, err := inst.FPDFPageObj_GetType(&r.FPDFPageObj_GetType{PageObject: obj.PageObject})
		if err != nil {
			return p, err
		}
		switch kind.Type {
		case enums.FPDF_PAGEOBJ_TEXT, enums.FPDF_PAGEOBJ_PATH:
		case enums.FPDF_PAGEOBJ_IMAGE:
			if p.vote == nil || dateBottom <= 0 || len(p.footerImages) >= 6 {
				p.visual = true
				continue
			}
			box, e := inst.FPDFPageObj_GetBounds(&r.FPDFPageObj_GetBounds{PageObject: obj.PageObject})
			if e != nil || !insideFooter(dateBottom, float64(box.Top), float64(box.Bottom), float64(box.Right-box.Left)) {
				p.visual = true
				continue
			}
			// A known stamp pasted across text cannot clear that text.
			under, e := inst.FPDFText_GetBoundedText(&r.FPDFText_GetBoundedText{TextPage: tp.TextPage, Left: float64(box.Left), Right: float64(box.Right), Top: float64(box.Top), Bottom: float64(box.Bottom)})
			if e != nil || strings.TrimSpace(under.Text) != "" {
				p.visual = true
				continue
			}
			size, e := inst.FPDFImageObj_GetImagePixelSize(&r.FPDFImageObj_GetImagePixelSize{ImageObject: obj.PageObject})
			if e != nil || size.Width == 0 || size.Height == 0 || size.Width > 1024 || size.Height > 1024 {
				p.visual = true
				continue
			}
			bm, e := inst.FPDFImageObj_GetRenderedBitmap(&r.FPDFImageObj_GetRenderedBitmap{Document: page.ByIndex.Document, Page: page, ImageObject: obj.PageObject})
			if e != nil {
				p.visual = true
				continue
			}
			buf, e := inst.FPDFBitmap_GetBuffer(&r.FPDFBitmap_GetBuffer{Bitmap: bm.Bitmap})
			if e == nil && len(buf.Buffer) > 0 {
				// Bind both pixel content and dimensions. Never persist the bitmap.
				pin, _ := json.Marshal([]any{size.Width, size.Height, math.Round(float64(box.Right-box.Left) * 100), math.Round(float64(box.Top-box.Bottom) * 100), digest(buf.Buffer)})
				p.footerImages = append(p.footerImages, digest(pin))
			} else {
				p.visual = true
			}
			if _, e := inst.FPDFBitmap_Destroy(&r.FPDFBitmap_Destroy{Bitmap: bm.Bitmap}); e != nil {
				return p, errInventory
			}
		default:
			p.visual = true
		}
	}
	if _, err := inst.FPDFText_ClosePage(&r.FPDFText_ClosePage{TextPage: tp.TextPage}); err != nil {
		return p, err
	}
	if len(p.footerImages) > 0 {
		p.visual = p.visual || !knownFooter(p.footerImages, os.Getenv("DOCUMENT_FOOTER_SHA256"))
	}
	return p, nil
}

// PDF coordinates increase upwards. Proximity alone never clears a page.
func insideFooter(dateBottom, top, bottom, width float64) bool {
	return width > 0 && width <= 150 && bottom < top && top-bottom <= 100 && top <= dateBottom-12 && bottom >= dateBottom-200
}

func knownFooter(pins []string, allowed string) bool {
	return len(pins) > 0 && allowed != "" && digest([]byte(strings.Join(pins, ","))) == allowed
}
