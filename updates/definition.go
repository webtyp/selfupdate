package updates

import "webtyp.com/model"

var SoftwareUpdateModel = model.Definition{
	Name:  "software_update",
	Wire:  true,
	Allow: model.Read,
	Rules: model.Rules{Read: model.AddMyBusinessRule},
	Fields: model.Fields{
		{Name: "version", Type: model.Text(), OmitEmpty: true},
		{Name: "available", Type: model.Text(), OmitEmpty: true}, // "" = nothing pending: the menu badge lights up when non-empty
		{Name: "phase", Type: model.Text(), OmitEmpty: true},     // idle|checking|available|applying|rolled_back|backing_up
		{Name: "message", Type: model.Text(), OmitEmpty: true},
	},
}

// SoftwareUpdateCheckModel records each "Check now" request (who and when).
var SoftwareUpdateCheckModel = model.Definition{
	Name:  "software_update_check",
	Allow: model.Create,
	Rules: model.Rules{Create: model.AddMyBusinessRule},
	Fields: model.Fields{
		{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}, OmitEmpty: true},
		{Name: "tenant_id", Type: model.Text(), NotNull: true, ServerOnly: true},
		{Name: "requested_by", Type: model.Text(), OmitEmpty: true, ServerOnly: true},
		{Name: "requested_at", Type: model.NanoTime(), OmitEmpty: true, ServerOnly: true},
	},
}

// SoftwareUpdateApplyModel records each "Apply" request (who and when).
var SoftwareUpdateApplyModel = model.Definition{
	Name:  "software_update_apply",
	Allow: model.Create,
	Rules: model.Rules{Create: model.AddMyBusinessRule},
	Fields: model.Fields{
		{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}, OmitEmpty: true},
		{Name: "tenant_id", Type: model.Text(), NotNull: true, ServerOnly: true},
		{Name: "requested_by", Type: model.Text(), OmitEmpty: true, ServerOnly: true},
		{Name: "requested_at", Type: model.NanoTime(), OmitEmpty: true, ServerOnly: true},
	},
}

// Definition declares the software_update module in the crud-by-declaration framework.
var Definition = model.ModuleDefinition{
	Name:     "software_update",
	Uses:     []model.ModuleUse{model.ManagesEverything},
	Entities: []model.Definition{SoftwareUpdateModel, SoftwareUpdateCheckModel, SoftwareUpdateApplyModel},
}
