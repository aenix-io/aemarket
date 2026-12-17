package forms

import "github.com/aenix-io/aemarket/pkg/sales"

// RenderPreview renders a form's own page as a visitor sees it, with the
// same template and styles as GET /f/{slug}, for the form builder's live
// preview of a version not saved yet. It carries no guard token, so a
// submission from the preview is refused.
func RenderPreview(f sales.Form) ([]byte, error) {
	return renderPage(f, nil, nil, nil, "")
}
