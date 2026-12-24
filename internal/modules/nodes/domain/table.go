package domain

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxRows = 200
const MaxTableBytes = 512 << 10

var columns = [...]string{"外部编号", "节点标识", "当前修订", "节点名称", "类型标识", "类型版本"}

type TableRow struct {
	Line            int
	Cells           [len(columns)]string
	Column, Problem string
}

func (r *TableRow) mark(i int, problem string) {
	if r.Problem != "" {
		return
	}
	if i >= 0 && i < len(columns) {
		r.Column = columns[i]
	} else {
		r.Column = "整行"
	}
	r.Problem = problem
}

func (r *TableRow) cell(i int, raw string) {
	if i < 0 || i >= len(r.Cells) {
		r.mark(-1, "请按模板填写六列")
		return
	}
	value := strings.TrimSpace(raw)
	first, _ := utf8.DecodeRuneInString(value)
	switch {
	case value == "":
		return
	case !utf8.ValidString(raw) || strings.IndexFunc(raw, unicode.IsControl) >= 0 || strings.ContainsRune(raw, '\ufeff'):
		r.mark(i, "不支持控制字符或换行")
	case strings.ContainsRune("=+-@＝＋－＠", first):
		r.mark(i, "请粘贴普通文本，不要输入公式")
	case utf8.RuneCountInString(value) > 128:
		r.mark(i, "单元格过长，请缩短至 128 字以内")
	default:
		r.Cells[i] = value
	}
}

func ReadTable(format, content string) ([]TableRow, error) {
	if len(content) == 0 || len(content) > base64.StdEncoding.EncodedLen(MaxTableBytes) {
		return nil, errors.New("清单不能为空或超过 512 KiB")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(content)
	if err != nil || len(raw) > MaxTableBytes {
		return nil, errors.New("文件编码或大小无效")
	}
	var rows []TableRow
	switch format {
	case "csv", "tsv":
		if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return nil, errors.New("请将清单另存为 UTF-8 文本")
		}
		reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))
		if format == "tsv" {
			reader.Comma = '\t'
		}
		reader.FieldsPerRecord = -1
		for {
			record, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, errors.New("分隔符或引号不完整，请核对文件格式")
			}
			line, _ := reader.FieldPos(0)
			r := TableRow{Line: line}
			if len(record) != len(columns) {
				r.mark(-1, "请按模板填写六列")
			}
			for i, cell := range record {
				r.cell(i, cell)
			}
			rows = append(rows, r)
			if len(rows) > MaxRows+1 {
				return nil, errors.New("请分批导入，每次最多 200 行")
			}
		}
	case "xlsx":
		rows, err = workbook(raw)
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("仅支持 CSV、TSV 或单工作表 XLSX")
	}
	if len(rows) == 0 || rows[0].Problem != "" || rows[0].Cells != columns {
		return nil, errors.New("首行应为外部编号、节点标识、当前修订、节点名称、类型标识、类型版本")
	}
	if len(rows) < 2 {
		return nil, errors.New("请在表头后填写数据")
	}
	return rows[1:], nil
}
