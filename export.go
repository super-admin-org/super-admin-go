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

// export downloads the list as CSV, or as an Excel workbook with
// _format=xlsx, with its columns, search, filters, and sort. which is all, page, or selected, which reads the rows' IDs from ids[].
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

	name := strings.ReplaceAll(res.slug, "/", "-") + "-" + time.Now().UTC().Format(time.DateOnly)
	excel := list.params.Get("_format") == "xlsx"
	if excel {
		name += ".xlsx"
	} else {
		name += ".csv"
	}

	download := web.StreamDownload(name, func(w io.Writer) error {
		var rows rowWriter
		if excel {
			sheet, err := newXLSX(w, res.title)
			if err != nil {
				return err
			}
			rows = sheet
		} else {
			// Excel reads a CSV file as UTF-8 only when it starts with this mark.
			if _, err := io.WriteString(w, "\uFEFF"); err != nil {
				return err
			}
			rows = csvRows{csv.NewWriter(w)}
		}
		titles := make([]string, len(list.columns))
		for i, c := range list.columns {
			titles[i] = c.title
		}
		if err := rows.Write(titles); err != nil {
			return err
		}
		if which == "page" {
			if err := res.writeRows(r, rows, items, list.columns); err != nil {
				return err
			}

			return rows.Close()
		}
		for chunk, err := range list.query.Chunk(r, exportChunk) {
			if err != nil {
				return err
			}
			if err := res.writeRows(r, rows, chunk, list.columns); err != nil {
				return err
			}
		}

		return rows.Close()
	})
	// The type is set because Windows can give .csv files another one.
	if excel {
		return download.WithHeader("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	}

	return download.WithHeader("Content-Type", "text/csv; charset=utf-8")
}

// rowWriter writes the rows of an export.
type rowWriter interface {
	Write(record []string) error
	Close() error
}

// csvRows writes CSV, where safeCell keeps text from running as a formula.
type csvRows struct{ *csv.Writer }

func (c csvRows) Write(record []string) error {
	safe := make([]string, len(record))
	for i, text := range record {
		safe[i] = safeCell(text)
	}

	return c.Writer.Write(safe)
}

func (c csvRows) Close() error {
	c.Flush()

	return c.Error()
}

func (res *ResourceOf[T]) writeRows(ctx context.Context, w rowWriter, items []T, columns []*Column[T]) error {
	for _, item := range items {
		cells := res.grid.row(ctx, item, columns)
		record := make([]string, len(cells))
		for i, cell := range cells {
			record[i] = cell.plain()
		}
		if err := w.Write(record); err != nil {
			return err
		}
	}

	return nil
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
