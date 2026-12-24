package domain

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func encoded(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func workbookFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	buf := new(bytes.Buffer)
	w := zip.NewWriter(buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestBoundedUTF8AndFormulaRows(t *testing.T) {
	header := strings.Join(columns[:], ",") + "\n"
	csv := "\ufeff" + header + "L1,,,\"设备,甲\",T1,1\nL2,,,  =B2,T1,1\n"
	rows, err := ReadTable("csv", encoded(csv))
	if err != nil || len(rows) != 2 || rows[0].Cells[3] != "设备,甲" || rows[1].Column != "节点名称" || rows[1].Line != 3 {
		t.Fatal(rows, err)
	}
	tab := strings.ReplaceAll(header+"L3,,,设备乙,T1,2\n", ",", "\t")
	if rows, err := ReadTable("tsv", encoded(tab)); err != nil || len(rows) != 1 || rows[0].Cells[0] != "L3" {
		t.Fatal(rows, err)
	}
	for _, bad := range []string{"", encoded("other\n"), "abc?", encoded(header + strings.Repeat("a,,,b,c,1\n", 201)), encoded(header + string([]byte{0xff})), encoded(strings.Repeat("0", MaxTableBytes+1))} {
		if _, err := ReadTable("csv", bad); err == nil {
			t.Fatal("invalid document accepted")
		}
	}
	for _, formula := range []string{"=CELL()", " @sum", " +SUM()", "-1", "＝test", "@x"} {
		p, err := ReadTable("csv", encoded(header+"A,,,"+formula+",T,1\n"))
		if err != nil || p[0].Problem == "" || p[0].Cells[3] != "" {
			t.Fatal(formula, p, err)
		}
	}
}

func TestSingleWorksheetAndMalformedArchives(t *testing.T) {
	var shared, headers strings.Builder
	for i, col := range columns {
		fmt.Fprintf(&shared, "<si><t>%s</t></si>", col)
		fmt.Fprintf(&headers, `<c r="%c1" t="s"><v>%d</v></c>`, 'A'+i, i)
	}
	const sheetName = "xl/worksheets/sheet1.xml"
	files := map[string]string{
		"xl/workbook.xml":      `<workbook><sheets><sheet name="工作表" sheetId="1"/></sheets></workbook>`,
		"xl/sharedStrings.xml": "<sst>" + shared.String() + "</sst>",
		sheetName: `<worksheet><sheetData><row r="1">` + headers.String() + `</row>
 <row r="2"><c r="A2" t="inlineStr"><is><t>L1</t></is></c>
 <c r="D2" t="inlineStr"><is><r><t>设备</t></r><r><t>甲</t></r></is></c>
 <c r="E2" t="str"><v>T1</v></c><c r="F2"><v>2</v></c></row>
 <row r="5"><c r="D5"><f>1+1</f><v>2</v></c></row></sheetData></worksheet>`,
	}
	rows, err := ReadTable("xlsx", workbookFixture(t, files))
	if err != nil || len(rows) != 2 || rows[0].Cells[3] != "设备甲" || rows[0].Cells[5] != "2" || rows[1].Column != "节点名称" || rows[1].Line != 5 || rows[1].Cells[3] != "" {
		t.Fatal(rows, err)
	}
	for _, name := range []string{"../outside", "xl/worksheets/sheet2.xml", "xl/vbaProject.bin", "xl/externalLinks/link.xml"} {
		files[name] = "extra"
		if _, err := ReadTable("xlsx", workbookFixture(t, files)); err == nil {
			t.Fatal(name)
		}
		delete(files, name)
	}
	original := files[sheetName]
	for _, bad := range []string{strings.Replace(original, "A2", "AA2", 1), strings.Replace(original, "<v>0", "<v>999", 1), "<!DOCTYPE data>" + original, strings.Repeat("a", maxExpanded+1)} {
		files[sheetName] = bad
		if _, err := ReadTable("xlsx", workbookFixture(t, files)); err == nil {
			t.Fatal("malformed input accepted")
		}
	}
	if _, err := ReadTable("xlsx", encoded("not a zip")); err == nil {
		t.Fatal("missing archive")
	}
}
