package domain

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
)

var errBook = errors.New("工作簿异常。请使用单个可见工作表，移除公式、宏和外部链接，或另存为 UTF-8 CSV")

const maxExpanded = 4 << 20

// Read only the workbook declaration, string table and single sheet. Never
// extract files, interpret formulas or follow relationships in an upload.
func workbook(data []byte) ([]TableRow, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 128 {
		return nil, errBook
	}
	files := map[string]*zip.File{}
	var total uint64
	for _, f := range z.File {
		name := strings.ToLower(f.Name)
		if strings.HasSuffix(name, "/") && f.UncompressedSize64 == 0 {
			dir := strings.TrimSuffix(name, "/")
			if dir == ".." || strings.HasPrefix(dir, "../") || path.IsAbs(dir) || path.Clean(dir) != dir || strings.ContainsAny(dir, "\\:") {
				return nil, errBook
			}
			continue
		}
		if files[name] != nil || path.IsAbs(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") ||
			strings.ContainsAny(name, "\\:") || f.Flags&1 != 0 || strings.HasSuffix(name, ".bin") ||
			strings.Contains(name, "externallinks/") || strings.Contains(name, "vbaproject") ||
			(strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") && name != "xl/worksheets/sheet1.xml") {
			return nil, errBook
		}
		if f.UncompressedSize64 > maxExpanded {
			return nil, errBook
		}
		total += f.UncompressedSize64
		if total > maxExpanded {
			return nil, errBook
		}
		files[name] = f
	}
	var sheets int
	err = scanXML(files["xl/workbook.xml"], func(t xml.Token) error {
		if v, ok := t.(xml.StartElement); ok {
			if v.Name.Local == "sheet" {
				sheets++
				if state := attribute(v, "state"); state != "" && state != "visible" {
					return errBook
				}
			}
			if v.Name.Local == "externalReference" {
				return errBook
			}
		}
		return nil
	})
	if err != nil || sheets != 1 {
		return nil, errBook
	}
	var shared []string
	if f := files["xl/sharedstrings.xml"]; f != nil {
		var b strings.Builder
		var item, text bool
		err = scanXML(f, func(t xml.Token) error {
			switch v := t.(type) {
			case xml.StartElement:
				if v.Name.Local == "si" {
					item = true
					b.Reset()
				}
				if v.Name.Local == "t" {
					text = true
				}
			case xml.CharData:
				if item && text {
					b.Write(v)
					if b.Len() > 4096 {
						return errBook
					}
				}
			case xml.EndElement:
				if v.Name.Local == "t" {
					text = false
				}
				if v.Name.Local == "si" {
					if len(shared) >= 4096 {
						return errBook
					}
					shared = append(shared, b.String())
					item = false
				}
			}
			return nil
		})
		if err != nil {
			return nil, errBook
		}
	}
	return sheet(files["xl/worksheets/sheet1.xml"], shared)
}

func scanXML(f *zip.File, visit func(xml.Token) error) error {
	if f == nil {
		return errBook
	}
	r, err := f.Open()
	if err != nil {
		return errBook
	}
	defer r.Close()
	in := io.LimitedReader{R: r, N: int64(f.UncompressedSize64) + 1}
	dec := xml.NewDecoder(&in)
	depth := 0
	for {
		t, err := dec.Token()
		if err == io.EOF && depth == 0 && in.N == 1 {
			return nil
		}
		if err != nil {
			return errBook
		}
		switch t.(type) {
		case xml.Directive:
			return errBook
		case xml.StartElement:
			depth++
			if depth > 48 {
				return errBook
			}
		case xml.EndElement:
			depth--
		}
		if err = visit(t); err != nil {
			return err
		}
	}
}

func attribute(v xml.StartElement, name string) string {
	for _, a := range v.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func sheet(f *zip.File, shared []string) ([]TableRow, error) {
	var rows []TableRow
	var row *TableRow
	var b strings.Builder
	var text, formula bool
	var kind string
	last, col, previous := 0, -1, -1
	err := scanXML(f, func(t xml.Token) error {
		switch v := t.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "row":
				n, err := strconv.Atoi(attribute(v, "r"))
				if row != nil || err != nil || n <= last || n > 1048576 || attribute(v, "hidden") == "1" {
					return errBook
				}
				last = n
				previous = -1
				row = &TableRow{Line: n}
			case "c":
				if row == nil || col != -1 {
					return errBook
				}
				ref := attribute(v, "r")
				if len(ref) < 2 || ref[0] < 'A' || ref[0] > 'F' || ref[1:] != strconv.Itoa(row.Line) {
					return errBook
				}
				col = int(ref[0] - 'A')
				if col <= previous {
					return errBook
				}
				previous = col
				b.Reset()
				kind = attribute(v, "t")
				formula = false
			case "f":
				formula = true
			case "v", "t":
				text = true
			}
		case xml.CharData:
			if col >= 0 && text {
				b.Write(v)
				if b.Len() > 4096 {
					return errBook
				}
			}
		case xml.EndElement:
			switch v.Name.Local {
			case "v", "t":
				text = false
			case "c":
				if row == nil || col < 0 {
					return errBook
				}
				value := b.String()
				if formula {
					row.mark(col, "请先将公式转换为普通值")
				} else {
					switch kind {
					case "s":
						n, err := strconv.Atoi(value)
						if err != nil || n < 0 || n >= len(shared) {
							return errBook
						}
						value = shared[n]
					case "", "n", "str", "inlineStr":
					default:
						row.mark(col, "仅支持文本和数字")
					}
					row.cell(col, value)
				}
				col = -1
			case "row":
				if row == nil || col != -1 {
					return errBook
				}
				if row.Problem != "" || row.Cells != [len(columns)]string{} {
					if len(rows) >= MaxRows+1 {
						return errors.New("每次最多导入 200 行")
					}
					rows = append(rows, *row)
				}
				row = nil
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}
