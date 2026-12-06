package cgu

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStreamCSVMapsThreeIndependentCandidateDatasets(t *testing.T) {
	tests := []struct {
		name       string
		dataset    string
		csv        string
		entityType string
		key        string
	}{
		{
			name:       "amendment",
			dataset:    DatasetAmendments,
			csv:        "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n2025,000001,1000.00,Autoria,individual\n",
			entityType: "amendment", key: "2025:000001",
		},
		{
			name:       "allocation",
			dataset:    DatasetBeneficiaries,
			csv:        "exercise,amendment_code,beneficiary_municipality_code,allocated_amount_brl,beneficiary_external_id\n2025,000001,4207304,25.00,00000999\n",
			entityType: "allocation", key: "2025:000001:00000999",
		},
		{
			name:       "expense document",
			dataset:    DatasetExpenseDocuments,
			csv:        "expense_document_id,amendment_code,document_amount_brl\n00000042,000001,1.20\n",
			entityType: "document", key: "000001:00000042",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var records []Record
			summary, err := StreamCSV(context.Background(), test.dataset, strings.NewReader(test.csv), CSVOptions{
				Delimiter: ',', ObservedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
			}, func(record Record) error {
				records = append(records, record)
				return nil
			})
			if err != nil {
				t.Fatalf("StreamCSV() error = %v", err)
			}
			if len(records) != 1 || records[0].ExternalKey != test.key || records[0].EntityType != test.entityType {
				t.Fatalf("mapped record = %#v; want one %s at key %q", records, test.entityType, test.key)
			}
			if records[0].ObservedAt.IsZero() || summary.Rows != 1 || summary.DatasetID != test.dataset {
				t.Fatalf("coverage/observation metadata = %#v, %#v", summary, records[0])
			}
			if summary.SourceSchemaVerified || summary.Complete {
				t.Fatalf("candidate fixture was overstated as verified or source-complete: %#v", summary)
			}
			var fields map[string]any
			if err := json.Unmarshal(records[0].Fields, &fields); err != nil {
				t.Fatal(err)
			}
			if _, exists := fields["municipality_ibge"]; exists {
				t.Fatalf("beneficiary municipality was promoted to execution territory: %s", records[0].Fields)
			}
			if records[0].SourceFields == nil {
				t.Fatal("original row fields were not preserved")
			}
		})
	}
}

func TestRecordUploadInputPreservesCandidateScopeForCore(t *testing.T) {
	input := "exercise,amendment_code,beneficiary_municipality_code,allocated_amount_brl,beneficiary_external_id\n" +
		"2025,000001,4207304,123.45,BEN-01\n"
	var record Record
	_, err := StreamCSV(context.Background(), DatasetBeneficiaries, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(value Record) error {
		record = value
		return nil
	})
	if err != nil {
		t.Fatalf("StreamCSV() error = %v", err)
	}
	coreInput, err := record.UploadInput("00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatalf("UploadInput() error = %v", err)
	}
	if coreInput.MappingVersion != CandidateMappingVersion || coreInput.ExternalKey != "2025:000001:BEN-01" ||
		coreInput.EntityType != "allocation" || coreInput.SourceURL != "" || len(coreInput.Coverage) == 0 || len(coreInput.Locator) == 0 {
		t.Fatalf("UploadInput() = %#v", coreInput)
	}
	var fields map[string]any
	if err := json.Unmarshal(coreInput.Fields, &fields); err != nil {
		t.Fatalf("unmarshal fields: %v", err)
	}
	if fields["beneficiary_municipality_code"] != "4207304" || fields["municipality_ibge"] != nil {
		t.Fatalf("candidate municipality scope promoted incorrectly: %#v", fields)
	}
	if _, err := record.UploadInput("not-a-tenant"); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("UploadInput(invalid tenant) error = %v, want ErrInvalidRecord", err)
	}
}

func TestStreamCSVKeepsExtraSourceColumnsOutOfNormalizedObservationJSON(t *testing.T) {
	input := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type,private_notes\n" +
		"2025,000001,1.00,Autoria,individual,do-not-publish-this-column\n"
	var got Record
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	serialized, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if got.SourceFields["private_notes"] != "do-not-publish-this-column" || strings.Contains(string(serialized), "do-not-publish-this-column") {
		t.Fatalf("source fields were not kept separate from normalized record: raw=%q serialized=%s", got.SourceFields["private_notes"], serialized)
	}
}

func TestImportCSVArchivesExactOriginalBytesWhileStreaming(t *testing.T) {
	input := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n2025,000001,1.00,Autoria,individual\n"
	var archived bytes.Buffer
	var got Record
	summary, err := ImportCSV(context.Background(), DatasetAmendments, strings.NewReader(input), &archived, CSVOptions{Delimiter: ','}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if archived.String() != input || summary.Rows != 1 || got.ExternalKey != "2025:000001" {
		t.Fatalf("CSV import raw archive or mapping mismatch: archived=%q summary=%#v record=%#v", archived.String(), summary, got)
	}
	_, err = ImportCSV(context.Background(), DatasetAmendments, strings.NewReader(input), nil, CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing raw archive writer error = %v", err)
	}
	_, err = ImportCSV(context.Background(), DatasetAmendments, strings.NewReader(input), failingArchiveWriter{}, CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, ErrRawArchiveFailed) {
		t.Fatalf("archive writer failure = %v; want ErrRawArchiveFailed", err)
	}
}

type failingArchiveWriter struct{}

func (failingArchiveWriter) Write([]byte) (int, error) {
	return 0, errors.New("raw archive storage detail")
}

func TestStreamCSVRejectsUnapprovedSourceURLsAndCanceledContexts(t *testing.T) {
	options := CSVOptions{Delimiter: ',', SourceURL: "https://attacker.invalid/download.csv"}
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(""), options, func(Record) error { return nil })
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unapproved source URL error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = StreamCSV(ctx, DatasetAmendments, strings.NewReader(""), CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error = %v", err)
	}
}

func TestSyntheticContractFixturesMapThreeRowsPerDatasetWithoutJoining(t *testing.T) {
	tests := []struct {
		dataset    string
		entityType string
	}{
		{dataset: DatasetAmendments, entityType: "amendment"},
		{dataset: DatasetBeneficiaries, entityType: "allocation"},
		{dataset: DatasetExpenseDocuments, entityType: "document"},
	}
	for _, test := range tests {
		t.Run(test.dataset, func(t *testing.T) {
			csvFixture := fixtureCSV(t, test.dataset)
			var records []Record
			summary, err := StreamCSV(context.Background(), test.dataset, bytes.NewReader(csvFixture), CSVOptions{Delimiter: ','}, func(record Record) error {
				records = append(records, record)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if summary.Rows != 3 || len(records) != 3 || summary.SourceSchemaVerified || summary.Complete {
				t.Fatalf("synthetic fixture coverage was misstated: summary=%#v records=%d", summary, len(records))
			}
			for _, record := range records {
				if record.EntityType != test.entityType || record.SourceFields == nil {
					t.Fatalf("wrong source grain or missing source fields: %#v", record)
				}
				var fields map[string]any
				if err := json.Unmarshal(record.Fields, &fields); err != nil {
					t.Fatal(err)
				}
				if _, exists := fields["municipality_ibge"]; exists {
					t.Fatalf("beneficiary location was joined as execution territory: %s", record.Fields)
				}
			}
		})
	}
}

func TestStreamCSVKeepsStableIdentityForRetificationsAndDuplicates(t *testing.T) {
	input := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n" +
		"2025,000001,1000.00,Autoria,individual\n" +
		"2025,000001,1200.00,Autoria,individual\n" +
		"2025,000001,1200.00,Autoria,individual\n"
	var records []Record
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{
		Delimiter: ',', ObservedAt: time.Now().UTC(),
	}, func(record Record) error {
		records = append(records, record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("got %d source rows; adapter must leave duplicate collapse to the core", len(records))
	}
	if records[0].ExternalKey != records[1].ExternalKey || records[1].ExternalKey != records[2].ExternalKey {
		t.Fatalf("retification changed source identity: %q %q %q", records[0].ExternalKey, records[1].ExternalKey, records[2].ExternalKey)
	}
	if string(records[0].Fields) == string(records[1].Fields) || string(records[1].Fields) != string(records[2].Fields) {
		t.Fatalf("source revisions were not preserved distinctly: %s | %s | %s", records[0].Fields, records[1].Fields, records[2].Fields)
	}
}

func TestStreamCSVNormalizesBRLWithoutChangingOriginalFields(t *testing.T) {
	input := "exercise;amendment_code;amount_brl;amendment_author_label;amendment_type\n2025;000001;1.234,00;Autoria;individual\n"
	var got Record
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ';'}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(got.Fields, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["authorized_amount"] != "1234.00" || got.SourceFields["amount_brl"] != "1.234,00" {
		t.Fatalf("BRL mapping failed to normalize and preserve source: fields=%v raw=%q", fields, got.SourceFields["amount_brl"])
	}
}

func TestStreamCSVRejectsAmbiguousBRLValueWithoutEchoingIt(t *testing.T) {
	input := "exercise;amendment_code;amount_brl;amendment_author_label;amendment_type\n2025;000001;1,234;Autoria;individual\n"
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ';'}, func(Record) error { return nil })
	if !errors.Is(err, ErrInvalidRecord) || strings.Contains(fmt.Sprint(err), "1,234") {
		t.Fatalf("error = %v; want sanitized ErrInvalidRecord for ambiguous BRL", err)
	}
}

func TestStreamCSVSupportsBOMAndExplicitLatin1(t *testing.T) {
	utf8CSV := "\ufeffexercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n2025,000001,1.00,Ação,individual\n"
	var got Record
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(utf8CSV), CSVOptions{Delimiter: ','}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil || got.SourceFields["amendment_author_label"] != "Ação" {
		t.Fatalf("UTF-8 BOM row = %#v, error=%v", got, err)
	}
	latin1CSV := []byte("exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n2025,000001,1.00,A\xe7\xe3o,individual\n")
	_, err = StreamCSV(context.Background(), DatasetAmendments, bytes.NewReader(latin1CSV), CSVOptions{Delimiter: ',', Encoding: "latin-1"}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil || got.SourceFields["amendment_author_label"] != "Ação" {
		t.Fatalf("Latin-1 row = %#v, error=%v", got, err)
	}
}

func TestStreamCSVBoundsRecordsAndPreservesMultilineQuotedValues(t *testing.T) {
	var output bytes.Buffer
	writer := csv.NewWriter(&output)
	if err := writer.Write([]string{"exercise", "amendment_code", "amount_brl", "amendment_author_label", "amendment_type"}); err != nil {
		t.Fatal(err)
	}
	wantLabel := "First line\nthen said \"hello\""
	if err := writer.Write([]string{"2025", "000001", "1.00", wantLabel, "individual"}); err != nil {
		t.Fatal(err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	var got Record
	if _, err := StreamCSV(context.Background(), DatasetAmendments, bytes.NewReader(output.Bytes()), CSVOptions{Delimiter: ','}, func(record Record) error {
		got = record
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got.SourceFields["amendment_author_label"] != wantLabel {
		t.Fatalf("multiline CSV value = %q; want %q", got.SourceFields["amendment_author_label"], wantLabel)
	}

	oversized := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type,extra\n" +
		"2025,000001,1.00,Autoria,individual," + strings.Repeat("x", 1<<20) + "\n"
	emitted := 0
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(oversized), CSVOptions{Delimiter: ','}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrRecordTooLarge) || emitted != 0 {
		t.Fatalf("oversized CSV record error=%v emitted=%d", err, emitted)
	}
}

func TestStreamCSVRejectsTooManyColumns(t *testing.T) {
	var input strings.Builder
	input.WriteString("exercise,amendment_code,amount_brl,amendment_author_label,amendment_type")
	for index := 5; index < 4097; index++ {
		input.WriteString(",extra")
	}
	input.WriteByte('\n')
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input.String()), CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, ErrTooManyColumns) {
		t.Fatalf("header column limit error = %v; want ErrTooManyColumns", err)
	}
	row := "2025,000001,1.00,Autoria,individual" + strings.Repeat(",x", 4092) + "\n"
	_, err = StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(
		"exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n"+row,
	), CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, ErrTooManyColumns) {
		t.Fatalf("row column limit error = %v; want ErrTooManyColumns", err)
	}
}

func TestStreamCSVDoesNotExposeRecordHandlerErrors(t *testing.T) {
	input := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n2025,000001,1.00,Autoria,individual\n"
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(Record) error {
		return errors.New("private source row or database detail")
	})
	if !errors.Is(err, ErrRecordHandler) || strings.Contains(fmt.Sprint(err), "private source row") {
		t.Fatalf("record handler error leaked details: %v", err)
	}
	_, err = StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(Record) error {
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CSV handler cancellation was hidden: %v", err)
	}
}

func TestStreamCSVValidatesOptionalBeneficiaryCNPJ(t *testing.T) {
	inputFor := func(cnpj string) string {
		return "exercise,amendment_code,beneficiary_municipality_code,allocated_amount_brl,beneficiary_external_id,beneficiary_cnpj\n" +
			"2025,000001,4207304,25.00,00000999," + cnpj + "\n"
	}
	var got Record
	if _, err := StreamCSV(context.Background(), DatasetBeneficiaries, strings.NewReader(inputFor("12345678000195")), CSVOptions{Delimiter: ','}, func(record Record) error {
		got = record
		return nil
	}); err != nil {
		t.Fatalf("valid optional CNPJ rejected: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(got.Fields, &fields); err != nil || fields["beneficiary_cnpj"] != "12345678000195" {
		t.Fatalf("validated CNPJ not preserved: fields=%v err=%v", fields, err)
	}
	_, err := StreamCSV(context.Background(), DatasetBeneficiaries, strings.NewReader(inputFor("12345678901234")), CSVOptions{Delimiter: ','}, func(Record) error { return nil })
	if !errors.Is(err, ErrInvalidRecord) || strings.Contains(fmt.Sprint(err), "12345678901234") {
		t.Fatalf("invalid CNPJ error = %v", err)
	}
}

func TestStreamCSVRejectsInvalidCandidateRowsWithoutEchoingSourceValues(t *testing.T) {
	secretLikeValue := "private-beneficiary-value-2981"
	input := "exercise,amendment_code,amount_brl,amendment_author_label,amendment_type\n" +
		"20ab," + secretLikeValue + ",1000.00,Autoria,individual\n"
	var emitted int
	_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("error = %v; want ErrInvalidRecord", err)
	}
	if strings.Contains(fmt.Sprint(err), secretLikeValue) {
		t.Fatalf("error exposed source value: %v", err)
	}
	if emitted != 0 {
		t.Fatalf("emitted %d records before invalid file was rejected", emitted)
	}
}

func TestStreamCSVRequiresExplicitDelimiterAndDataset(t *testing.T) {
	for _, test := range []struct {
		name    string
		dataset string
		options CSVOptions
	}{
		{name: "delimiter", dataset: DatasetAmendments, options: CSVOptions{}},
		{name: "dataset", dataset: "unknown", options: CSVOptions{Delimiter: ','}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := StreamCSV(context.Background(), test.dataset, strings.NewReader("x\ny\n"), test.options, func(Record) error { return nil })
			want := ErrInvalidInput
			if test.dataset == "unknown" {
				want = ErrUnsupportedDataset
			}
			if !errors.Is(err, want) {
				t.Fatalf("error = %v; want %v", err, want)
			}
		})
	}
}

func TestStreamJSONRecordsUsesSameMappingAndPreservesNumericTokens(t *testing.T) {
	input := `[{"exercise":2025,"amendment_code":"000001","amount_brl":1.20,"amendment_author_label":"Autoria","amendment_type":"individual"}]`
	var got Record
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(input), JSONOptions{
		ObservedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
	}, func(record Record) error {
		got = record
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ExternalKey != "2025:000001" || got.SourceFields["amendment_code"] != "000001" || got.SourceFields["amount_brl"] != "1.20" {
		t.Fatalf("JSON mapping lost candidate identity or numeric token: %#v", got)
	}
}

func TestStreamJSONRejectsInvalidUTF8BeforeEmitting(t *testing.T) {
	input := []byte(`[{"exercise":2025,"amendment_code":"000001","amount_brl":"1.20","amendment_author_label":"`)
	input = append(input, 0xff)
	input = append(input, []byte(`","amendment_type":"individual"}]`)...)
	emitted := 0
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, bytes.NewReader(input), JSONOptions{}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrInvalidInput) || emitted != 0 {
		t.Fatalf("invalid UTF-8 error=%v emitted=%d", err, emitted)
	}
}

func TestStreamJSONBoundsEachRecordBeforeMapping(t *testing.T) {
	input := `[{"exercise":2025,"amendment_code":"000001","amount_brl":"1.20","amendment_author_label":"Autoria","amendment_type":"individual","extra":"` + strings.Repeat("x", 1<<20) + `"}]`
	emitted := 0
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(input), JSONOptions{}, func(Record) error {
		emitted++
		return nil
	})
	if !errors.Is(err, ErrRecordTooLarge) || emitted != 0 {
		t.Fatalf("oversized JSON record error=%v emitted=%d", err, emitted)
	}
}

func TestStreamJSONDoesNotExposeRecordHandlerErrors(t *testing.T) {
	input := `[{"exercise":2025,"amendment_code":"000001","amount_brl":"1.20","amendment_author_label":"Autoria","amendment_type":"individual"}]`
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(input), JSONOptions{}, func(Record) error {
		return errors.New("private source row or database detail")
	})
	if !errors.Is(err, ErrRecordHandler) || strings.Contains(fmt.Sprint(err), "private source row") {
		t.Fatalf("record handler error leaked details: %v", err)
	}
	_, err = StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(input), JSONOptions{}, func(Record) error {
		return context.DeadlineExceeded
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("JSON handler deadline was hidden: %v", err)
	}
}

func TestStreamJSONEnforcesTotalInputLimitWhileSkippingWhitespace(t *testing.T) {
	_, err := StreamJSONRecords(context.Background(), DatasetAmendments, strings.NewReader(strings.Repeat(" ", 11)), JSONOptions{MaxBytes: 10}, func(Record) error {
		return nil
	})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("oversized whitespace response error=%v; want ErrResponseTooLarge", err)
	}
}

func TestExpenseDocumentCandidateKeyDoesNotDependOnOptionalExercise(t *testing.T) {
	var keys []string
	for _, input := range []string{
		"expense_document_id,amendment_code,document_amount_brl\n00000042,000001,1.20\n",
		"exercise,expense_document_id,amendment_code,document_amount_brl\n2025,00000042,000001,1.20\n",
	} {
		_, err := StreamCSV(context.Background(), DatasetExpenseDocuments, strings.NewReader(input), CSVOptions{Delimiter: ','}, func(record Record) error {
			keys = append(keys, record.ExternalKey)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) != 2 || keys[0] != "000001:00000042" || keys[0] != keys[1] {
		t.Fatalf("optional exercise changed document key: %v", keys)
	}
}

func TestNewAPIClientRequiresExplicitCredentialConfiguration(t *testing.T) {
	if _, err := NewAPIClient(APIConfig{APIKeyHeader: "chave-api-dados"}); !errors.Is(err, ErrAuthorizationRequired) {
		t.Fatalf("missing credential error = %v", err)
	}
	if _, err := NewAPIClient(APIConfig{APIKeyHeader: "Authorization", APIKey: ""}); !errors.Is(err, ErrAuthorizationRequired) {
		t.Fatalf("missing token error = %v", err)
	}
	if _, err := NewAPIClient(APIConfig{APIKeyHeader: "bad\rheader", APIKey: "secret-value"}); !errors.Is(err, ErrInvalidAPIConfig) {
		t.Fatalf("invalid header error = %v", err)
	}
}

func TestAPIClientPinsOfficialHostSendsCredentialInHeaderAndFollowsLinkPages(t *testing.T) {
	var requested []string
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = append(requested, request.URL.String())
		if request.URL.Host != OfficialAPIHost || request.URL.Scheme != "https" {
			t.Fatalf("request escaped official origin: %s", request.URL)
		}
		if got := request.Header.Get("chave-api-dados"); got != "secret-value" {
			t.Fatalf("authorization header = %q", got)
		}
		if strings.Contains(request.URL.String(), "secret-value") {
			t.Fatal("credential was placed in the request URL")
		}
		body := `[{"exercise":2025,"amendment_code":"000001","amount_brl":"1.00","amendment_author_label":"Autoria","amendment_type":"individual"}]`
		headers := make(http.Header)
		if len(requested) == 1 {
			headers.Set("Link", "</api/ponto?page=2>; rel=\"next\"")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "chave-api-dados", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"codigo": {"000001"}}
	var pages []APIPage
	count, err := client.FetchPages(context.Background(), "/api/ponto", query, func(page APIPage) error {
		pages = append(pages, page)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || len(pages) != 2 || !strings.Contains(requested[0], "codigo=000001") || !strings.Contains(requested[1], "page=2") {
		t.Fatalf("page fetch count=%d pages=%d requests=%v", count, len(pages), requested)
	}
}

func TestAPIClientImportsPaginatedJSONAndArchivesRawPagesBeforeMapping(t *testing.T) {
	var requested []string
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = append(requested, request.URL.String())
		body := `[{"exercise":2025,"amendment_code":"000001","amount_brl":"1.20","amendment_author_label":"Autoria","amendment_type":"individual"}]`
		headers := make(http.Header)
		if request.URL.Query().Get("page") == "2" {
			body = `[{"exercise":2024,"amendment_code":"000002","amount_brl":"2.30","amendment_author_label":"Bancada","amendment_type":"bancada"}]`
			headers.Set("ETag", `"shared-validator"`)
		} else {
			headers.Set("Link", `</api/ponto?page=2>; rel="next"`)
			headers.Set("ETag", `"shared-validator"`)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	var archived []APIPage
	var records []Record
	var callbackOrder []string
	result, err := client.ImportJSON(context.Background(), DatasetAmendments, "/api/ponto", url.Values{"codigo": {"000001"}}, JSONOptions{}, func(page APIPage) error {
		archivedPage := page
		archivedPage.Body = bytes.Clone(page.Body)
		archived = append(archived, archivedPage)
		callbackOrder = append(callbackOrder, "archive")
		page.Body[0] = '!'
		return nil
	}, func(record Record) error {
		records = append(records, record)
		callbackOrder = append(callbackOrder, "record")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pages != 2 || result.Rows != 2 || len(archived) != 2 || len(records) != 2 || result.Complete || result.SourceSchemaVerified {
		t.Fatalf("API import summary=%#v archived=%d records=%d", result, len(archived), len(records))
	}
	if len(result.Exercises) != 2 || result.Exercises[0] != "2024" || result.Exercises[1] != "2025" {
		t.Fatalf("merged exercise coverage = %v", result.Exercises)
	}
	for index, page := range archived {
		if page.SourceURL != "https://"+OfficialAPIHost+"/api/ponto" || len(page.Body) == 0 || page.Body[0] != '[' ||
			page.FetchedAt.IsZero() || strings.Contains(page.SourceURL, "codigo=") {
			t.Fatalf("page %d raw archival metadata unsafe or incomplete: %#v", index, page)
		}
	}
	if records[0].ExternalKey != "2025:000001" || records[1].ExternalKey != "2024:000002" ||
		records[0].SourceVersion != `"shared-validator"` || records[1].SourceVersion != `"shared-validator"` {
		t.Fatalf("page data/version mapping = %#v", records)
	}
	for index, record := range records {
		var locator struct {
			PageNumber int `json:"page_number"`
			RowNumber  int `json:"row_number"`
		}
		if err := json.Unmarshal(record.Locator, &locator); err != nil {
			t.Fatal(err)
		}
		if locator.PageNumber != index+1 || locator.RowNumber != 1 {
			t.Fatalf("page-aware locator %d = %#v; want page %d row 1", index, locator, index+1)
		}
	}
	if strings.Join(callbackOrder, ",") != "archive,record,archive,record" {
		t.Fatalf("raw pages were not staged before page mapping: %v", callbackOrder)
	}
	if strings.Contains(requested[0], "secret-value") || strings.Contains(requested[0], "apiKey") {
		t.Fatalf("query/credential leaked into request: %v", requested)
	}
}

func TestAPIClientRejectsCrossOriginPaginationBeforeForwardingCredential(t *testing.T) {
	requests := 0
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Link": {"<https://attacker.invalid/steal>; rel=\"next\""}},
			Body:       io.NopCloser(strings.NewReader("[]")), Request: request,
		}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error { return nil })
	if !errors.Is(err, ErrInvalidPagination) || requests != 1 {
		t.Fatalf("error=%v requests=%d; cross-origin next link must not be requested", err, requests)
	}
}

func TestAPIClientRejectsConflictingNextLinks(t *testing.T) {
	requests := 0
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Link": {"</api/ponto?page=2>; rel=\"next\", </api/ponto?page=3>; rel=\"next\""}},
			Body:       io.NopCloser(strings.NewReader("[]")), Request: request,
		}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error { return nil })
	if !errors.Is(err, ErrInvalidPagination) || requests != 1 {
		t.Fatalf("error=%v requests=%d; conflicting next links must be rejected", err, requests)
	}
}

func TestAPIClientRejectsMalformedNextTarget(t *testing.T) {
	requests := 0
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Link": {`bad-url; rel="next"`}},
			Body:       io.NopCloser(strings.NewReader("[]")), Request: request,
		}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error { return nil })
	if !errors.Is(err, ErrInvalidPagination) || requests != 1 {
		t.Fatalf("error=%v requests=%d; malformed next target must be rejected", err, requests)
	}
}

func TestAPIClientSanitizesUpstreamErrorsAndBoundsResponses(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     int
		body       string
		want       error
		maxBytes   int64
		wantStatus int
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: "secret-value", want: ErrUpstreamStatus, wantStatus: http.StatusUnauthorized},
		{name: "too large", status: http.StatusOK, body: "123456", want: ErrResponseTooLarge, maxBytes: 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(test.body)), Request: request}, nil
			})
			client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport, MaxResponseBytes: test.maxBytes})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error { return nil })
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v; want %v", err, test.want)
			}
			if strings.Contains(fmt.Sprint(err), "secret-value") || strings.Contains(fmt.Sprint(err), test.body) {
				t.Fatalf("error exposed credential or upstream body: %v", err)
			}
			if test.wantStatus != 0 {
				var upstream UpstreamError
				if !errors.As(err, &upstream) || upstream.StatusCode != test.wantStatus {
					t.Fatalf("upstream status not retained safely: %#v", err)
				}
			}
		})
	}
}

func TestAPIClientRejectsCredentialQueryParametersAndRedirects(t *testing.T) {
	requests := 0
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: request}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x-api-key", "key", "secret", "apiKey", "access_token", "chave-api-dados", "access_key", "private_key", "signature", "sig"} {
		if _, err := client.FetchPages(context.Background(), "/api/ponto", url.Values{name: {"secret-value"}}, func(APIPage) error { return nil }); !errors.Is(err, ErrInvalidAPIConfig) {
			t.Errorf("credential query parameter %q error = %v", name, err)
		}
		options := CSVOptions{Delimiter: ',', SourceURL: "https://" + OfficialAPIHost + "/api/ponto?" + url.QueryEscape(name) + "=secret-value"}
		_, err := StreamCSV(context.Background(), DatasetAmendments, strings.NewReader(""), options, func(Record) error { return nil })
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("source URL credential query %q error = %v", name, err)
		}
	}
	if requests != 0 {
		t.Fatalf("credential query parameters reached transport %d times", requests)
	}
	redirectTransport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://attacker.invalid/"}}, Body: io.NopCloser(strings.NewReader("secret-value")), Request: request}, nil
	})
	redirectClient, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: redirectTransport})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := redirectClient.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error { return nil }); !errors.Is(err, ErrUnexpectedRedirect) {
		t.Fatalf("redirect error = %v", err)
	}
}

func TestAPIClientDoesNotExposePageHandlerErrors(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: request}, nil
	})
	client, err := NewAPIClient(APIConfig{APIKeyHeader: "X-Source-Key", APIKey: "secret-value", Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error {
		return errors.New("private source body or credential secret-value")
	})
	if !errors.Is(err, ErrRecordHandler) || strings.Contains(fmt.Sprint(err), "private source body") || strings.Contains(fmt.Sprint(err), "secret-value") {
		t.Fatalf("page handler error leaked details: %v", err)
	}
	_, err = client.FetchPages(context.Background(), "/api/ponto", nil, func(APIPage) error {
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("API page handler cancellation was hidden: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func fixtureCSV(t *testing.T, datasetID string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "sources", "FED-01", "fixtures", datasetID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SampleKind string `json:"sample_kind"`
		Records    []struct {
			Fields map[string]json.RawMessage `json:"fields"`
		} `json:"records"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SampleKind != "synthetic" || len(fixture.Records) != 3 {
		t.Fatalf("fixture is not the documented three-record synthetic contract: kind=%q rows=%d", fixture.SampleKind, len(fixture.Records))
	}
	contract, err := contractFor(datasetID)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := csv.NewWriter(&output)
	if err := writer.Write(contract.required); err != nil {
		t.Fatal(err)
	}
	for _, record := range fixture.Records {
		row := make([]string, len(contract.required))
		for index, name := range contract.required {
			raw, exists := record.Fields[name]
			if !exists {
				t.Fatalf("fixture field %q is missing", name)
			}
			value, err := jsonScalarString(raw)
			if err != nil {
				t.Fatalf("fixture field %q is not a scalar", name)
			}
			row[index] = value
		}
		if err := writer.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
