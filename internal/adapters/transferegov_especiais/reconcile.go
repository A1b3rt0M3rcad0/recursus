package transferegov_especiais

import (
	"sort"
	"strings"
)

const (
	FED01SourceID          = "FED-01"
	FED01DatasetAmendments = "emendas_parlamentares"
)

type DatasetRef struct {
	SourceID  string
	DatasetID string
}

type DatasetEvidence struct {
	SchemaVerified bool
	Complete       bool
}

type ReferenceRecord struct {
	SourceID    string
	DatasetID   string
	ExternalKey string
	Fields      map[string]string
}

type LinkStatus string

const (
	LinkCandidateUnverified LinkStatus = "candidate_unverified"
	LinkLinked              LinkStatus = "linked"
	LinkOrphaned            LinkStatus = "orphaned"
	LinkAmbiguous           LinkStatus = "ambiguous"
	LinkMissingReference    LinkStatus = "missing_reference"
)

// ReferenceLink contains identifiers only. Financial values are deliberately
// excluded so reconciliation cannot merge or add values from different stages.
type ReferenceLink struct {
	SourceDataset      DatasetRef `json:"source_dataset"`
	SourceExternalKey  string     `json:"source_external_key"`
	TargetDataset      DatasetRef `json:"target_dataset"`
	TargetReference    string     `json:"target_reference,omitempty"`
	TargetExternalKeys []string   `json:"target_external_keys,omitempty"`
	Status             LinkStatus `json:"status"`
}

type relationshipRule struct {
	sourceDataset DatasetRef
	targetDataset DatasetRef
	sourceField   string
	targetField   string
}

var fed02Relationships = []relationshipRule{
	{
		sourceDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetActionPlans},
		targetDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetAmendments},
		sourceField:   "amendment_code",
		targetField:   "amendment_code",
	},
	{
		sourceDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetActionPlans},
		targetDataset: DatasetRef{SourceID: FED01SourceID, DatasetID: FED01DatasetAmendments},
		sourceField:   "amendment_code",
		targetField:   "amendment_code",
	},
	{
		sourceDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetInstallments},
		targetDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetActionPlans},
		sourceField:   "action_plan_id",
		targetField:   "action_plan_id",
	},
	{
		sourceDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetBeneficiaries},
		targetDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetActionPlans},
		sourceField:   "action_plan_id",
		targetField:   "action_plan_id",
	},
	{
		sourceDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetExecutionDocuments},
		targetDataset: DatasetRef{SourceID: SourceID, DatasetID: DatasetActionPlans},
		sourceField:   "action_plan_id",
		targetField:   "action_plan_id",
	},
}

// ReconcileReferences reports candidate links among FED-02 datasets and from
// FED-02 plans to FED-01 amendments. It only classifies a link or orphan when
// both datasets declare verified schemas and complete snapshots; otherwise it
// returns candidate_unverified even if current rows happen to match.
func ReconcileReferences(records []ReferenceRecord, evidence map[DatasetRef]DatasetEvidence) ([]ReferenceLink, error) {
	indexes := make(map[DatasetRef]map[string]map[string]struct{})
	for _, record := range records {
		if strings.TrimSpace(record.SourceID) != record.SourceID || record.SourceID == "" ||
			strings.TrimSpace(record.DatasetID) != record.DatasetID || record.DatasetID == "" ||
			len(record.ExternalKey) > MaxExternalKeyBytes || strings.ContainsAny(record.ExternalKey, "\x00\r\n") {
			return nil, ErrInvalidInput
		}
		ref := DatasetRef{SourceID: record.SourceID, DatasetID: record.DatasetID}
		for _, rule := range fed02Relationships {
			if ref != rule.targetDataset {
				continue
			}
			value := record.Fields[rule.targetField]
			if value == "" || record.ExternalKey == "" {
				continue
			}
			byValue := indexes[ref]
			if byValue == nil {
				byValue = make(map[string]map[string]struct{})
				indexes[ref] = byValue
			}
			keys := byValue[value]
			if keys == nil {
				keys = make(map[string]struct{})
				byValue[value] = keys
			}
			keys[record.ExternalKey] = struct{}{}
		}
	}

	links := make([]ReferenceLink, 0)
	for _, record := range records {
		sourceRef := DatasetRef{SourceID: record.SourceID, DatasetID: record.DatasetID}
		for _, rule := range fed02Relationships {
			if sourceRef != rule.sourceDataset {
				continue
			}
			reference := record.Fields[rule.sourceField]
			matched := indexes[rule.targetDataset][reference]
			targetKeys := make([]string, 0, len(matched))
			for key := range matched {
				targetKeys = append(targetKeys, key)
			}
			sort.Strings(targetKeys)

			link := ReferenceLink{
				SourceDataset: sourceRef, SourceExternalKey: record.ExternalKey,
				TargetDataset: rule.targetDataset, TargetReference: reference,
				TargetExternalKeys: targetKeys, Status: LinkCandidateUnverified,
			}
			if evidence[sourceRef].SchemaVerified && evidence[sourceRef].Complete &&
				evidence[rule.targetDataset].SchemaVerified && evidence[rule.targetDataset].Complete {
				switch {
				case reference == "":
					link.Status = LinkMissingReference
				case len(targetKeys) == 0:
					link.Status = LinkOrphaned
				case len(targetKeys) == 1:
					link.Status = LinkLinked
				default:
					link.Status = LinkAmbiguous
				}
			}
			links = append(links, link)
		}
	}
	sort.Slice(links, func(i, j int) bool {
		left, right := links[i], links[j]
		if left.SourceDataset.SourceID != right.SourceDataset.SourceID {
			return left.SourceDataset.SourceID < right.SourceDataset.SourceID
		}
		if left.SourceDataset.DatasetID != right.SourceDataset.DatasetID {
			return left.SourceDataset.DatasetID < right.SourceDataset.DatasetID
		}
		if left.SourceExternalKey != right.SourceExternalKey {
			return left.SourceExternalKey < right.SourceExternalKey
		}
		return left.TargetDataset.SourceID+"/"+left.TargetDataset.DatasetID < right.TargetDataset.SourceID+"/"+right.TargetDataset.DatasetID
	})
	return links, nil
}
