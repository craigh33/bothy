//go:build desktop

package workspace

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

func (d *dashboard) sharePreview() {
	d.model.ReviewShare(d.ctx, func(review viewmodel.ShareReview) {
		text := widget.NewLabel(strings.Join(review.Lines(), "\n"))
		text.Wrapping = fyne.TextWrapBreak
		prompt := dialog.NewCustomConfirm(
			i18n.T("Share preview"),
			i18n.T("Publish"),
			i18n.T("Cancel"),
			container.NewVScroll(text),
			func(confirmed bool) {
				d.model.ConfirmShare(d.ctx, review, confirmed, func(address string) {
					ui.Transcript(d.window, i18n.T("Published"), address)
				})
			},
			d.window,
		)
		const width, height = 520, 320
		prompt.Resize(ui.DialogSize(d.window, width, height))
		prompt.Show()
	})
}
