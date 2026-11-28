package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/depado/gorich/survey"
	"github.com/depado/isobump/internal/store"
)

// pickImages lets the user choose which sources to download. A nil selection
// means the user cancelled.
func pickImages(ctx context.Context, ents []entry) ([]int, error) {
	available := 0
	for _, e := range ents {
		if e.err == nil {
			available++
		}
	}
	if available == 0 {
		return nil, errors.New("no source is available")
	}

	idx, err := survey.MultiSelect(ctx, "Select images to download", surveyItems(ents))
	if errors.Is(err, survey.ErrAborted) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return idx, nil
}

// surveyItems maps resolved sources to prompt rows. Unavailable sources stay
// visible but disabled; a current image is shown as up to date (selecting it is
// a no-op in cmdAdd).
func surveyItems(ents []entry) []survey.Item {
	items := make([]survey.Item, len(ents))
	for i, e := range ents {
		items[i] = survey.Item{Label: "[bold]" + e.src.Title() + "[/]"}
		switch {
		case e.err != nil:
			items[i].Description = "unavailable"
			items[i].Disabled = true
		case !e.hasCur:
			items[i].Description = fmt.Sprintf("%s · %s", e.rel.Version, store.HumanSize(e.rel.Size))
		case e.cur.Version == e.rel.Version:
			items[i].Description = fmt.Sprintf("%s · %s · up to date", e.cur.Version, store.HumanSize(e.rel.Size))
		default:
			items[i].Description = fmt.Sprintf("%s → %s · %s", e.cur.Version, e.rel.Version, store.HumanSize(e.rel.Size))
		}
	}
	return items
}
