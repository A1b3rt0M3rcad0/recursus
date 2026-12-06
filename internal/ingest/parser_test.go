package ingest

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func baseOptions(contentType string) Options {
	return Options{
		ContentType:       contentType,
		Encoding:          "auto",
		Delimiter:         ",",
		HeaderRow:         1,
		SheetName:         "Data",
		ExternalKeyColumn: "id",
		ObservedAtColumn:  "date",
		ObservedAtLayouts: []string{"2006-01-02"},
		Columns: map[string]FieldMapping{
			"id":     {Target: "official_id", Type: "identifier", Required: true},
			"amount": {Target: "amount", Type: "money"},
			"note":   {Target: "note", Type: "string"},
		},
	}
}

func TestCSVPreservesStringIDsAndNullVersusZero(t *testing.T) {
	input := []byte("id,date,amount,note,unmapped\n00123,2025-02-03,0,,ignored\n00124,2025-02-04,\"0\",memo,ignored\n")
	result, err := Parse(input, baseOptions("text/csv"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.InputCount != 2 || result.Report.AcceptedCount != 2 || len(result.Report.UnmappedColumns) != 1 ||
		result.Report.UnmappedColumns[0] != "unmapped" {
		t.Fatalf("unexpected report: %+v", result.Report)
	}
	if result.Rows[0].ExternalKey != "00123" || !result.Rows[0].ObservedAt.Equal(time.Date(2025, 2, 3, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("identifier or date was not preserved: %+v", result.Rows[0])
	}
	var fields map[string]any
	if err := json.Unmarshal(result.Rows[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["official_id"] != "00123" || fields["amount"] != "0.00" || fields["note"] != nil {
		t.Fatalf("zero and null were conflated or ID was changed: %#v", fields)
	}
	report, err := json.Marshal(result.Report)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(report, []byte("00123")) || bytes.Contains(report, []byte("memo")) {
		t.Fatalf("row report exposed source values: %s", report)
	}
	digest := sha256.Sum256(input)
	if result.Report.ContentSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("report checksum = %q, want SHA-256 %x", result.Report.ContentSHA256, digest)
	}
	if len(result.Report.Sample) != 2 || len(result.Report.Sample[0].Fields) != 3 ||
		result.Report.Sample[0].Fields[0].Target != "amount" || result.Report.Sample[0].Fields[0].Type != "money" {
		t.Fatalf("bounded structural sample is missing mapped field metadata: %+v", result.Report.Sample)
	}
	if result.Rows[1].ExternalKey != "00124" {
		t.Fatalf("leading zero identifier changed: %q", result.Rows[1].ExternalKey)
	}
}

func TestCSVUsesExplicitSnapshotTimestampWhenRowsHaveNoDateColumn(t *testing.T) {
	observedAt := time.Date(2026, 12, 5, 10, 30, 0, 0, time.FixedZone("source", -3*60*60))
	options := Options{
		ContentType: "text/csv", Encoding: "utf-8", Delimiter: ";", HeaderRow: 1,
		ExternalKeyColumn: "instrument_code", ObservedAt: observedAt,
		Columns: map[string]FieldMapping{
			"instrument_code":    {Target: "instrument_code", Type: "identifier", Required: true},
			"planned_amount_brl": {Target: "planned_amount_brl", Type: "money", Required: true},
		},
	}
	input := []byte("instrument_code;planned_amount_brl\n2023TE000123;1.234,50\n")
	result, err := Parse(input, options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 1 || result.Rows[0].ExternalKey != "2023TE000123" ||
		!result.Rows[0].ObservedAt.Equal(observedAt.UTC()) {
		t.Fatalf("snapshot import lost key/timestamp: result=%#v", result)
	}
	var fields map[string]any
	if err := json.Unmarshal(result.Rows[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["instrument_code"] != "2023TE000123" || fields["planned_amount_brl"] != "1234.50" {
		t.Fatalf("snapshot import changed ID or amount: %#v", fields)
	}
}

func TestExternalKeyOverridesApplyBeforeDuplicateDetection(t *testing.T) {
	input := []byte("id,date,amount,note\n00123,2025-02-03,0,first\n00123,2025-02-03,0,first\n")
	options := baseOptions("text/csv")
	result, err := ParseReaderWithExternalKeys(bytes.NewReader(input), options, map[int]string{
		2: "2023:2023TE000123:EVENT1",
		3: "2023:2023TE000123:EVENT1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 1 || result.Report.IgnoredCount != 1 || result.Report.DuplicateCount != 1 ||
		len(result.Rows) != 2 || result.Rows[0].ExternalKey != "2023:2023TE000123:EVENT1" ||
		result.Rows[1].ExternalKey != result.Rows[0].ExternalKey || result.Rows[1].Status != "duplicate" {
		t.Fatalf("external keys were not applied before duplicate detection: %#v", result)
	}
}

func TestSnapshotTimestampIsExplicitAndExclusiveOfDateColumn(t *testing.T) {
	options := baseOptions("text/csv")
	options.ObservedAt = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	if _, err := Parse([]byte("id,date,amount,note\n00123,2025-01-01,1.00,n\n"), options); !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("snapshot timestamp plus row date should be rejected, got %v", err)
	}
	options.ObservedAt = time.Time{}
	options.ObservedAtColumn = ""
	if _, err := Parse([]byte("id,amount,note\n00123,1.00,n\n"), options); !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("missing row date and snapshot timestamp should be rejected, got %v", err)
	}
}

func TestCSVAcceptsUTF8BOM(t *testing.T) {
	input := append([]byte{0xef, 0xbb, 0xbf}, []byte("id,date,amount,note\n00123,2025-02-03,0,memo\n")...)
	result, err := Parse(input, baseOptions("text/csv"))
	if err != nil || result.Report.AcceptedCount != 1 || result.Rows[0].ExternalKey != "00123" {
		t.Fatalf("CSV with UTF-8 BOM = %#v, error = %v", result.Report, err)
	}
}

func TestAmbiguousDateIsQuarantined(t *testing.T) {
	options := baseOptions("text/csv")
	options.ObservedAtLayouts = []string{"02/01/2006", "01/02/2006"}
	result, err := Parse([]byte("id,date,amount,note\n00123,02/03/2025,10.00,x\n"), options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.RejectedCount != 1 || result.Report.AcceptedCount != 0 ||
		result.Rows[0].Status != "rejected" || len(result.Rows[0].ErrorCodes) != 1 ||
		result.Rows[0].ErrorCodes[0] != "date_ambiguous" {
		t.Fatalf("ambiguous date was not quarantined: %+v", result.Report)
	}
}

func TestDuplicateCSVColumnsAreFatal(t *testing.T) {
	_, err := Parse([]byte("id,ID,date,amount,note\n00123,x,2025-01-01,1.00,n\n"), baseOptions("text/csv"))
	if !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("expected duplicate header rejection, got %v", err)
	}
}

func TestJSONPreservesStringIDsAndNullVersusZero(t *testing.T) {
	input := []byte(`[{"id":"00123","date":"2025-02-03","amount":"0","note":null},{"id":"00124","date":"2025-02-04","amount":0,"note":"memo"}]`)
	result, err := Parse(input, baseOptions("application/json"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 2 || result.Rows[0].ExternalKey != "00123" {
		t.Fatalf("unexpected JSON parse result: %+v", result.Report)
	}
	var first map[string]any
	if err := json.Unmarshal(result.Rows[0].Fields, &first); err != nil {
		t.Fatal(err)
	}
	if first["official_id"] != "00123" || first["amount"] != "0.00" || first["note"] != nil {
		t.Fatalf("JSON zero and null were conflated or ID was changed: %#v", first)
	}
}

func TestJSONRejectsDuplicateKeysAndNumericIdentifiers(t *testing.T) {
	_, err := Parse([]byte(`[{"id":"00123","ID":"00124","date":"2025-01-01","amount":"1.00"}]`), baseOptions("application/json"))
	if !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("expected duplicate JSON key rejection, got %v", err)
	}
	result, err := Parse([]byte(`[{"id":123,"date":"2025-01-01","amount":"1.00","note":null}]`), baseOptions("application/json"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.RejectedCount != 1 || result.Rows[0].Status != "rejected" {
		t.Fatalf("numeric identifier was silently accepted: %+v", result.Report)
	}
}

func TestLatin1CSVIsDecoded(t *testing.T) {
	input := []byte("id,date,amount,note,name\n00123,2025-01-01,1,ok,caf\xe9\n")
	options := baseOptions("text/csv")
	options.Columns["name"] = FieldMapping{Target: "name", Type: "string"}
	result, err := Parse(input, options)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(result.Rows[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["name"] != "café" {
		t.Fatalf("Latin-1 value decoded incorrectly: %#v", fields["name"])
	}
}

func TestMoneyGroupingAndAmbiguity(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
		err   string
	}{
		{input: "R$ 1.234,56", want: "1234.56"},
		{input: "1.234.567,89", want: "1234567.89"},
		{input: "1,234.56", want: "1234.56"},
		{input: "1,234,567", want: "1234567.00"},
		{input: "1.234", err: "money_ambiguous"},
		{input: "12.34,56", err: "money_invalid"},
	} {
		got, err := normalizeMoney(test.input)
		if test.err != "" {
			if err == nil || err.Error() != test.err {
				t.Errorf("normalizeMoney(%q) error = %v, want %s", test.input, err, test.err)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("normalizeMoney(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
}

func TestXLSXReadsSelectedSheetAndNormalizesBRLMoney(t *testing.T) {
	input := makeXLSX(t, map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c><c r="B1" t="inlineStr"><is><t>date</t></is></c><c r="C1" t="inlineStr"><is><t>amount</t></is></c><c r="D1" t="inlineStr"><is><t>note</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>00123</t></is></c><c r="B2" t="inlineStr"><is><t>2025-02-03</t></is></c><c r="C2" t="inlineStr"><is><t>R$ 1.234,56</t></is></c><c r="D2" t="inlineStr"><is><t></t></is></c></row></sheetData></worksheet>`,
	})
	options := baseOptions("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	options.Delimiter = ""
	result, err := Parse(input, options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 1 || result.Rows[0].ExternalKey != "00123" {
		t.Fatalf("unexpected XLSX parse result: %+v", result.Report)
	}
	var fields map[string]any
	if err := json.Unmarshal(result.Rows[0].Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["amount"] != "1234.56" || fields["note"] != nil {
		t.Fatalf("XLSX normalization failed: %#v", fields)
	}
}

func TestXLSXZipBombIsRejectedBeforeReadingEntries(t *testing.T) {
	var bomb bytes.Buffer
	writer := zip.NewWriter(&bomb)
	entry, err := writer.Create("xl/large.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(bytes.Repeat([]byte{'x'}, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = Parse(bomb.Bytes(), baseOptions("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"))
	if !errors.Is(err, ErrZipBomb) {
		t.Fatalf("expected zip bomb rejection, got %v", err)
	}
}

func TestXLSXRejectsColumnOverflowAndOutOfRangeReferences(t *testing.T) {
	if column, err := columnIndex("A1"); err != nil || column != 0 {
		t.Fatalf("first XLSX column = %d, %v; want 0, nil", column, err)
	}
	for _, reference := range []string{"XFD1", "GKGWBYLWRXTLPQ2"} {
		if _, err := columnIndex(reference); !errors.Is(err, ErrInvalidFile) {
			t.Errorf("columnIndex(%q) error = %v, want ErrInvalidFile", reference, err)
		}
	}
}

func TestXLSXRejectsWorksheetRowOverflowWhileStreaming(t *testing.T) {
	var sheet strings.Builder
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	sheet.WriteString(`<row r="1"><c r="A1" t="inlineStr"><is><t>id</t></is></c></row>`)
	for row := 2; row <= MaxRows+2; row++ {
		fmt.Fprintf(&sheet, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>x</t></is></c></row>`, row, row)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	input := makeXLSX(t, map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   sheet.String(),
	})
	options := baseOptions("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	options.Delimiter = ""
	if _, err := Parse(input, options); !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("expected worksheet row limit rejection, got %v", err)
	}
}

func TestXLSXRejectsSharedStringOverflowWhileStreaming(t *testing.T) {
	var shared strings.Builder
	shared.WriteString(`<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for index := 0; index <= MaxCells; index++ {
		fmt.Fprintf(&shared, `<si><t>item-%d</t></si>`, index)
	}
	shared.WriteString(`</sst>`)
	input := makeXLSX(t, map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       shared.String(),
		"xl/worksheets/sheet1.xml":   `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c></row><row r="2"><c r="A2" t="s"><v>0</v></c></row></sheetData></worksheet>`,
	})
	options := baseOptions("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	options.Delimiter = ""
	if _, err := Parse(input, options); !errors.Is(err, ErrInvalidFile) {
		t.Fatalf("expected shared-string limit rejection, got %v", err)
	}
}

func TestDuplicateRowsAreCountedAsIgnored(t *testing.T) {
	input := []byte("id,date,amount,note\n00123,2025-01-01,1.00,x\n00123,2025-01-01,1.00,x\n")
	result, err := Parse(input, baseOptions("text/csv"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 1 || result.Report.IgnoredCount != 1 || result.Report.DuplicateCount != 1 ||
		result.Rows[1].Status != "duplicate" {
		t.Fatalf("duplicate row was not reported: %+v", result.Report)
	}
}

func TestDuplicateExternalKeyWithChangedDateIsQuarantined(t *testing.T) {
	input := []byte("id,date,amount,note\n00123,2025-01-01,1.00,x\n00123,2025-01-02,1.00,x\n")
	result, err := Parse(input, baseOptions("text/csv"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.AcceptedCount != 1 || result.Report.RejectedCount != 1 || result.Report.DuplicateCount != 0 ||
		result.Rows[1].Status != "rejected" || len(result.Rows[1].ErrorCodes) != 1 ||
		result.Rows[1].ErrorCodes[0] != "external_key_conflict" {
		t.Fatalf("changed source row was silently counted as a duplicate: %+v", result.Report)
	}
}

func TestOverlongExternalKeyIsQuarantinedWithSafeRowReference(t *testing.T) {
	key := bytes.Repeat([]byte{'1'}, 513)
	input := append([]byte("id,date,amount,note\n"), key...)
	input = append(input, []byte(",2025-01-01,1.00,x\n")...)
	result, err := Parse(input, baseOptions("text/csv"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.RejectedCount != 1 || result.Rows[0].Status != "rejected" ||
		result.Rows[0].ExternalKey == "" || len(result.Rows[0].ExternalKey) > 512 {
		t.Fatalf("overlong source key was not safely quarantined: %+v", result.Rows[0])
	}
}

func TestCSVRejectsMixedMunicipalities(t *testing.T) {
	input := []byte("municipality_ibge,id,date,amount,note\n4207304,00123,2025-01-01,1.00,x\n4205407,00124,2025-01-02,1.00,y\n")
	_, err := Parse(input, baseOptions("text/csv"))
	if !errors.Is(err, ErrMunicipality) {
		t.Fatalf("expected mixed municipality rejection, got %v", err)
	}
}

func TestCSVRequiresMunicipalityInEveryMappedRow(t *testing.T) {
	options := baseOptions("text/csv")
	options.Columns["city"] = FieldMapping{Target: "Municipality_IBGE", Type: "identifier"}
	input := []byte("id,date,amount,note,city\n00123,2025-01-01,1.00,x,4207304\n00124,2025-01-02,1.00,y,\n")
	_, err := Parse(input, options)
	if !errors.Is(err, ErrMunicipality) {
		t.Fatalf("expected missing mapped municipality rejection, got %v", err)
	}
}

func TestNonCSVCannotMapMunicipality(t *testing.T) {
	options := baseOptions("application/json")
	options.Columns["city"] = FieldMapping{Target: "municipality_ibge", Type: "identifier"}
	_, err := Parse([]byte(`[{"id":"00123","date":"2025-01-01","amount":"1.00","city":"4207304"}]`), options)
	if !errors.Is(err, ErrMunicipality) {
		t.Fatalf("expected non-CSV municipality mapping rejection, got %v", err)
	}
}

func makeXLSX(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for name, contents := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
