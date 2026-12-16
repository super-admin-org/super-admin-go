package admin

import (
	"context"
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

// exportChunk is how many rows an export loads at a time.
const exportChunk = 500

// export downloads the list as CSV, with its columns, search, filters, and
// sort. which is all, page, or selected, which reads the rows' IDs from ids[].
func (res *ResourceOf[T]) export(r *web.Request, list *listing[T], which string) *web.Response {
	var items []T
	switch which {
	case "all":
	case "page":
		page, err := list.paginate(r)
		if err != nil {
			return web.Fail(err)
		}
		items = page.Items()
	case "selected":
		ids, err := res.parseIDs(db.From(r).Dialect(), list.params.texts("ids[]"))
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		list.query = whereAny(list.query, res.grid.idColumn, ids)
	default:
		return web.Abort(http.StatusBadRequest)
	}

	name := strings.ReplaceAll(res.slug, "/", "-") + "-" + time.Now().UTC().Format(time.DateOnly) + ".csv"

	// The type is set below because Windows can give .csv files another one.
	return web.StreamDownload(name, func(w io.Writer) error {
		// Excel reads a CSV file as UTF-8 only when it starts with this mark.
		if _, err := io.WriteString(w, "\uFEFF"); err != nil {
			return err
		}
		rows := csv.NewWriter(w)
		titles := make([]string, len(res.grid.columns))
		for i, c := range res.grid.columns {
			titles[i] = safeCell(c.title)
		}
		if err := rows.Write(titles); err != nil {
			return err
		}
		if which == "page" {
			return res.writeRows(r, rows, items)
		}
		for chunk, err := range list.query.Chunk(r, exportChunk) {
			if err != nil {
				return err
			}
			if err := res.writeRows(r, rows, chunk); err != nil {
				return err
			}
		}
		rows.Flush()

		return rows.Error()
	}).WithHeader("Content-Type", "text/csv; charset=utf-8")
}

func (res *ResourceOf[T]) writeRows(ctx context.Context, w *csv.Writer, items []T) error {
	for _, item := range items {
		cells := res.grid.row(ctx, item)
		record := make([]string, len(cells))
		for i, cell := range cells {
			record[i] = safeCell(cell.plain())
		}
		if err := w.Write(record); err != nil {
			return err
		}
	}
	w.Flush()

	return w.Error()
}

// safeCell keeps a spreadsheet from running text as a formula: it puts an
// apostrophe before text that starts like one. Numbers such as -5 stay as
// they are.
func safeCell(text string) string {
	if text == "" || !strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return text
	}
	if _, err := strconv.ParseFloat(text, 64); err == nil {
		return text
	}

	return "'" + text
}
