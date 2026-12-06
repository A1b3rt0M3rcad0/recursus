package transferegov_especiais

import "testing"

func TestReconcileReferencesRequiresVerifiedCompleteSnapshotsAndNeverAggregatesAmounts(t *testing.T) {
	refs := []ReferenceRecord{
		{SourceID: "FED-02", DatasetID: DatasetActionPlans, ExternalKey: "000017", Fields: map[string]string{"amendment_code": "000051", "action_plan_id": "000017"}},
		{SourceID: "FED-02", DatasetID: DatasetActionPlans, ExternalKey: "000018", Fields: map[string]string{"amendment_code": "000099"}},
		{SourceID: "FED-02", DatasetID: DatasetInstallments, ExternalKey: "000017:000001", Fields: map[string]string{"action_plan_id": "000017"}},
		{SourceID: "FED-01", DatasetID: FED01DatasetAmendments, ExternalKey: "2025:000051", Fields: map[string]string{"amendment_code": "000051", "amount_brl": "500.00"}},
	}

	candidate, err := ReconcileReferences(refs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidate) != 5 {
		t.Fatalf("reference links = %#v; want one per declared relationship", candidate)
	}
	for _, link := range candidate {
		if link.Status != LinkCandidateUnverified {
			t.Fatalf("unverified source data was promoted to a confirmed relation: %#v", link)
		}
	}

	evidence := map[DatasetRef]DatasetEvidence{
		{SourceID: "FED-02", DatasetID: DatasetActionPlans}:     {SchemaVerified: true, Complete: true},
		{SourceID: "FED-02", DatasetID: DatasetInstallments}:    {SchemaVerified: true, Complete: true},
		{SourceID: "FED-01", DatasetID: FED01DatasetAmendments}: {SchemaVerified: true, Complete: true},
	}
	classified, err := ReconcileReferences(refs, evidence)
	if err != nil {
		t.Fatal(err)
	}
	statuses := make(map[string]LinkStatus, len(classified))
	for _, link := range classified {
		statuses[link.SourceDataset.DatasetID+":"+link.SourceExternalKey+":"+link.TargetDataset.DatasetID] = link.Status
		if len(link.TargetExternalKeys) > 1 && link.Status != LinkAmbiguous {
			t.Fatalf("multiple target records were not marked ambiguous: %#v", link)
		}
	}
	if statuses[DatasetActionPlans+":000017:"+FED01DatasetAmendments] != LinkLinked ||
		statuses[DatasetActionPlans+":000018:"+FED01DatasetAmendments] != LinkOrphaned ||
		statuses[DatasetInstallments+":000017:000001:"+DatasetActionPlans] != LinkLinked {
		t.Fatalf("verified complete snapshots did not classify links safely: %#v", statuses)
	}
	if len(classified[0].TargetExternalKeys) == 0 {
		t.Fatalf("reconciliation lost source identifiers: %#v", classified[0])
	}
}

func TestReconcileReferencesKeepsIncompleteAndAmbiguousLinksExplicit(t *testing.T) {
	refs := []ReferenceRecord{
		{SourceID: "FED-02", DatasetID: DatasetActionPlans, ExternalKey: "000017", Fields: map[string]string{"amendment_code": "000051"}},
		{SourceID: "FED-01", DatasetID: FED01DatasetAmendments, ExternalKey: "2025:000051", Fields: map[string]string{"amendment_code": "000051"}},
		{SourceID: "FED-01", DatasetID: FED01DatasetAmendments, ExternalKey: "2026:000051", Fields: map[string]string{"amendment_code": "000051"}},
	}
	evidence := map[DatasetRef]DatasetEvidence{
		{SourceID: "FED-02", DatasetID: DatasetActionPlans}:     {SchemaVerified: true, Complete: true},
		{SourceID: "FED-01", DatasetID: FED01DatasetAmendments}: {SchemaVerified: true, Complete: true},
	}
	links, err := ReconcileReferences(refs, evidence)
	if err != nil {
		t.Fatal(err)
	}
	var fed01Link *ReferenceLink
	for index := range links {
		if links[index].TargetDataset.SourceID == FED01SourceID {
			fed01Link = &links[index]
		}
	}
	if len(links) != 2 || fed01Link == nil || fed01Link.Status != LinkAmbiguous || len(fed01Link.TargetExternalKeys) != 2 {
		t.Fatalf("ambiguous official IDs were incorrectly selected: %#v", links)
	}

	evidence[DatasetRef{SourceID: "FED-01", DatasetID: FED01DatasetAmendments}] = DatasetEvidence{SchemaVerified: true, Complete: false}
	links, err = ReconcileReferences(refs, evidence)
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		if link.TargetDataset.SourceID == FED01SourceID && link.Status != LinkCandidateUnverified {
			t.Fatalf("incomplete target snapshot produced a definitive link: %#v", link)
		}
	}
}
