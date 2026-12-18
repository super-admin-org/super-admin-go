package admin

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// xlsxWriter writes an Excel workbook of one sheet, row by row, so a long
// export needs little memory. The first row is the headings, which stay in
// view and are bold. A cell that holds a plain number is a number; any other
// is text, so Excel runs no formula of it.
type xlsxWriter struct {
	archive *zip.Writer
	sheet   *bufio.Writer
	rows    int
	err     error
}

func newXLSX(w io.Writer, title string) (*xlsxWriter, error) {
	x := &xlsxWriter{archive: zip.NewWriter(w)}
	for _, part := range []struct{ name, body string }{
		{"[Content_Types].xml", xlsxContentTypes},
		{"_rels/.rels", xlsxRels},
		{"xl/workbook.xml", strings.Replace(xlsxWorkbook, "{name}", sheetName(title), 1)},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRels},
		{"xl/styles.xml", xlsxStyles},
	} {
		file, err := x.archive.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(file, part.body); err != nil {
			return nil, err
		}
	}
	file, err := x.archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	x.sheet = bufio.NewWriter(file)
	_, err = x.sheet.WriteString(xml.Header + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetData>`)

	return x, err
}

// Write adds a row.
func (x *xlsxWriter) Write(record []string) error {
	if x.err != nil {
		return x.err
	}
	x.rows++
	var b strings.Builder
	b.WriteString(`<row r="` + strconv.Itoa(x.rows) + `">`)
	for i, text := range record {
		ref := columnLetters(i) + strconv.Itoa(x.rows)
		switch {
		case x.rows == 1:
			b.WriteString(`<c r="` + ref + `" s="1" t="inlineStr"><is><t xml:space="preserve">` + xmlText(text) + `</t></is></c>`)
		case plainNumber.MatchString(text):
			b.WriteString(`<c r="` + ref + `"><v>` + text + `</v></c>`)
		case text != "":
			b.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">` + xmlText(text) + `</t></is></c>`)
		}
	}
	b.WriteString(`</row>`)
	_, x.err = x.sheet.WriteString(b.String())

	return x.err
}

// Close finishes the workbook.
func (x *xlsxWriter) Close() error {
	if x.err != nil {
		return x.err
	}
	if _, err := x.sheet.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	if err := x.sheet.Flush(); err != nil {
		return err
	}

	return x.archive.Close()
}

// plainNumber matches the numbers that a cell holds as numbers: no leading
// zeros, which an ID or a phone number may need, and no more than 15 digits,
// which Excel keeps exactly.
var plainNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,15})?$`)

// columnLetters returns the letters of a column: A for 0, Z, AA, and so on.
func columnLetters(i int) string {
	letters := ""
	for i++; i > 0; i = (i - 1) / 26 {
		letters = string(rune('A'+(i-1)%26)) + letters
	}

	return letters
}

// xmlText escapes text, without the characters that XML can't hold.
func xmlText(text string) string {
	text = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF && r != utf8.RuneError {
			return r
		}

		return -1
	}, text)
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(text))

	return b.String()
}

// sheetName is the title as Excel accepts a sheet's name.
func sheetName(title string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return ' '
		}

		return r
	}, strings.TrimSpace(title))
	if runes := []rune(name); len(runes) > 31 {
		name = string(runes[:31])
	}
	if strings.Trim(name, " '") == "" {
		name = "Sheet1"
	}

	return xmlText(name)
}

const xlsxContentTypes = xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
	`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
	`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
	`</Types>`

const xlsxRels = xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
	`</Relationships>`

const xlsxWorkbook = xml.Header + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
	`<sheets><sheet name="{name}" sheetId="1" r:id="rId1"/></sheets></workbook>`

const xlsxWorkbookRels = xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
	`</Relationships>`

const xlsxStyles = xml.Header + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
	`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
	`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs>` +
	`</styleSheet>`
