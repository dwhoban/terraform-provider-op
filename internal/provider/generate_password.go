// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/1password/onepassword-sdk-go"
	int64validator "github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	stringvalidator "github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const (
	generatePasswordDefaultField = "password"
	generatedPasswordPrivateKey  = "generated_password"
)

// generatePasswordModel decodes the generate_password block. Field is only
// present on generic op_item resources.
type generatePasswordModel struct {
	Field          types.String `tfsdk:"field"`
	Mode           types.String `tfsdk:"mode"`
	Length         types.Int64  `tfsdk:"length"`
	IncludeDigits  types.Bool   `tfsdk:"include_digits"`
	IncludeSymbols types.Bool   `tfsdk:"include_symbols"`
	Capitalize     types.Bool   `tfsdk:"capitalize"`
	WordCount      types.Int64  `tfsdk:"word_count"`
	Rotation       types.Int64  `tfsdk:"rotation"`
}

func nullGeneratePasswordModel() generatePasswordModel {
	return generatePasswordModel{
		Field:          types.StringNull(),
		Mode:           types.StringNull(),
		Length:         types.Int64Null(),
		IncludeDigits:  types.BoolNull(),
		IncludeSymbols: types.BoolNull(),
		Capitalize:     types.BoolNull(),
		WordCount:      types.Int64Null(),
		Rotation:       types.Int64Null(),
	}
}

// generatePasswordResourceSchema builds the shared generate_password block.
// includeField adds the generic op_item target-field selector.
func generatePasswordResourceSchema(includeField bool) schema.SingleNestedAttribute {
	attributes := map[string]schema.Attribute{
		"mode": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Recipe: `random`, `pin`, or `memorable`.",
			Validators:          []validator.String{stringvalidator.OneOf("random", "pin", "memorable")},
		},
		"length": schema.Int64Attribute{
			Optional:            true,
			MarkdownDescription: "Length for `random` (default 32) and `pin` (default 6) recipes, between 1 and 64.",
			Validators:          []validator.Int64{int64validator.Between(1, 64)},
		},
		"include_digits": schema.BoolAttribute{
			Optional:            true,
			MarkdownDescription: "Random recipe: include digits (default true).",
		},
		"include_symbols": schema.BoolAttribute{
			Optional:            true,
			MarkdownDescription: "Random recipe: include symbols (default true).",
		},
		"capitalize": schema.BoolAttribute{
			Optional:            true,
			MarkdownDescription: "Memorable recipe: capitalize words (default true).",
		},
		"word_count": schema.Int64Attribute{
			Optional:            true,
			MarkdownDescription: "Memorable recipe: word count (default 4).",
		},
		"rotation": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(0),
			MarkdownDescription: "Increment to generate a new password without changing the recipe. Any change to this block regenerates the password in place.",
			Validators:          []validator.Int64{int64validator.AtLeast(0)},
		},
	}
	if includeField {
		attributes["field"] = schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(generatePasswordDefaultField),
			MarkdownDescription: "Target field in `fields`, matched by exact `id` first and then exact `title`. Defaults to `password`.",
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	return schema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Generate a password with this recipe and write it into the target field. The generated value is never stored in Terraform state " +
			"or read back from 1Password. Changing this block, including `rotation`, regenerates the password in place.",
		Attributes: attributes,
	}
}

// generatePasswordFromValue decodes a generate_password object value. It
// returns false when the attribute is absent, null, or unknown.
func generatePasswordFromValue(v attr.Value) (generatePasswordModel, bool) {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return nullGeneratePasswordModel(), false
	}
	obj, ok := v.(basetypes.ObjectValue)
	if !ok {
		return nullGeneratePasswordModel(), false
	}
	attrs := obj.Attributes()
	m := nullGeneratePasswordModel()
	if s, ok := attrs["field"].(types.String); ok {
		m.Field = s
	}
	if s, ok := attrs["mode"].(types.String); ok {
		m.Mode = s
	}
	if n, ok := attrs["length"].(types.Int64); ok {
		m.Length = n
	}
	if b, ok := attrs["include_digits"].(types.Bool); ok {
		m.IncludeDigits = b
	}
	if b, ok := attrs["include_symbols"].(types.Bool); ok {
		m.IncludeSymbols = b
	}
	if b, ok := attrs["capitalize"].(types.Bool); ok {
		m.Capitalize = b
	}
	if n, ok := attrs["word_count"].(types.Int64); ok {
		m.WordCount = n
	}
	if n, ok := attrs["rotation"].(types.Int64); ok {
		m.Rotation = n
	}
	return m, true
}

func generatePasswordConfigured(v attr.Value) bool {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return false
	}
	return true
}

func generatePasswordSelector(m generatePasswordModel) string {
	if m.Field.IsNull() || m.Field.IsUnknown() || m.Field.ValueString() == "" {
		return generatePasswordDefaultField
	}
	return m.Field.ValueString()
}

func passwordRecipeFromGenerateModel(m generatePasswordModel) (onepassword.PasswordRecipe, error) {
	return passwordRecipeFromConfig(&generatePasswordActionModel{
		Mode:           m.Mode,
		Length:         m.Length,
		IncludeDigits:  m.IncludeDigits,
		IncludeSymbols: m.IncludeSymbols,
		Capitalize:     m.Capitalize,
		WordCount:      m.WordCount,
	})
}

func generatePasswordValue(ctx context.Context, m generatePasswordModel) (string, error) {
	recipe, err := passwordRecipeFromGenerateModel(m)
	if err != nil {
		return "", err
	}
	generated, err := onepassword.Secrets.GeneratePassword(ctx, recipe)
	if err != nil {
		return "", fmt.Errorf("generating %s password: %w", m.Mode.ValueString(), err)
	}
	return generated.Password, nil
}

func generatePasswordChanged(plan, state attr.Value) bool {
	planNull := plan == nil || plan.IsNull()
	stateNull := state == nil || state.IsNull()
	if planNull || stateNull {
		return planNull != stateNull
	}
	return !plan.Equal(state)
}

// generatedPasswordMarker records that a resource's target field is
// provider-generated, so Read keeps hiding it even after generate_password is
// removed from configuration.
type generatedPasswordMarker struct {
	Field string `json:"field"`
}

type privateData interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func readGeneratedPasswordMarker(ctx context.Context, p privateData) (generatedPasswordMarker, bool) {
	if p == nil {
		return generatedPasswordMarker{}, false
	}
	raw, diags := p.GetKey(ctx, generatedPasswordPrivateKey)
	if diags.HasError() || len(raw) == 0 {
		return generatedPasswordMarker{}, false
	}
	var m generatedPasswordMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return generatedPasswordMarker{}, false
	}
	return m, true
}

func writeGeneratedPasswordMarker(ctx context.Context, p privateData, field string) diag.Diagnostics {
	if p == nil {
		return nil
	}
	raw, err := json.Marshal(generatedPasswordMarker{Field: field})
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error encoding generated password marker", err.Error())
		return diags
	}
	return p.SetKey(ctx, generatedPasswordPrivateKey, raw)
}

func clearGeneratedPasswordMarker(ctx context.Context, p privateData) diag.Diagnostics {
	if p == nil {
		return nil
	}
	return p.SetKey(ctx, generatedPasswordPrivateKey, nil)
}

// findItemFieldTarget locates a field in op_item's fields list: exact id
// first, then exact title.
func findItemFieldTarget(fields []itemFieldModel, selector string) (int, error) {
	var byID []int
	for i := range fields {
		if !fields[i].ID.IsNull() && !fields[i].ID.IsUnknown() && fields[i].ID.ValueString() == selector {
			byID = append(byID, i)
		}
	}
	if len(byID) == 1 {
		return byID[0], nil
	}
	if len(byID) > 1 {
		return -1, fmt.Errorf("field %q matches multiple fields by id", selector)
	}
	var byTitle []int
	for i := range fields {
		if fields[i].Title.ValueString() == selector {
			byTitle = append(byTitle, i)
		}
	}
	if len(byTitle) == 1 {
		return byTitle[0], nil
	}
	if len(byTitle) > 1 {
		return -1, fmt.Errorf("field %q matches multiple fields by title", selector)
	}
	return -1, fmt.Errorf("no field matching %q; add a field with id or title %q to fields", selector, selector)
}

// findSDKFieldTarget locates a field in a 1Password item: exact id first,
// then exact title.
func findSDKFieldTarget(fields []onepassword.ItemField, selector string) (int, error) {
	var byID []int
	for i := range fields {
		if fields[i].ID == selector {
			byID = append(byID, i)
		}
	}
	if len(byID) == 1 {
		return byID[0], nil
	}
	if len(byID) > 1 {
		return -1, fmt.Errorf("field %q matches multiple item fields by id", selector)
	}
	var byTitle []int
	for i := range fields {
		if fields[i].Title == selector {
			byTitle = append(byTitle, i)
		}
	}
	if len(byTitle) == 1 {
		return byTitle[0], nil
	}
	if len(byTitle) > 1 {
		return -1, fmt.Errorf("field %q matches multiple item fields by title", selector)
	}
	return -1, fmt.Errorf("no item field matching %q", selector)
}

func itemFieldTypeName(f itemFieldModel) string {
	if f.FieldType.IsNull() || f.FieldType.IsUnknown() || f.FieldType.ValueString() == "" {
		return "Text"
	}
	return f.FieldType.ValueString()
}

// validateItemGeneratePasswordTarget checks the op_item target field.
// rejectUnknown is true during ValidateConfig, where an unknown value means
// the user configured an expression for the field and conflicts with
// generate_password. During Create/Update, an unknown value can be the
// Optional+Computed placeholder and is not a conflict.
func validateItemGeneratePasswordTarget(fields []itemFieldModel, selector string, rejectUnknown bool) (int, error) {
	idx, err := findItemFieldTarget(fields, selector)
	if err != nil {
		return -1, err
	}
	f := fields[idx]
	if itemFieldTypeName(f) != "Concealed" {
		return -1, fmt.Errorf("target field %q must have type = \"Concealed\"", selector)
	}
	if !f.Value.IsNull() {
		if f.Value.IsUnknown() {
			if rejectUnknown {
				return -1, fmt.Errorf("target field %q has a value; remove it or remove generate_password", selector)
			}
		} else {
			return -1, fmt.Errorf("target field %q has a value; remove it or remove generate_password", selector)
		}
	}
	return idx, nil
}

// passwordFieldFromSpec builds the canonical 1Password field for a typed spec
// field carrying the generated password.
func passwordFieldFromSpec(f categoryFieldSpec, value string) onepassword.ItemField {
	field := onepassword.ItemField{
		ID:        f.FieldID,
		Title:     f.Title,
		FieldType: f.Type,
		Value:     value,
	}
	if f.SectionID != "" {
		sectionID := f.SectionID
		field.SectionID = &sectionID
	}
	return field
}

func attrStringConfigured(v attr.Value) bool {
	s, ok := v.(types.String)
	return ok && !s.IsNull() && !s.IsUnknown() && s.ValueString() != ""
}

// categoryGeneratedPasswordField decides the target password field for a
// category resource update: generate a new value when generate_password
// changed, otherwise preserve the existing remote password when the generator
// is active, was active, or is being removed without an explicit password.
func categoryGeneratedPasswordField(
	ctx context.Context,
	spec categorySpec,
	planAttrs, stateAttrs map[string]attr.Value,
	currentFields []onepassword.ItemField,
	markerFound bool,
) (*onepassword.ItemField, error) {
	pf, ok := spec.passwordField()
	if !ok {
		return nil, nil
	}
	planGen, planActive := generatePasswordFromValue(planAttrs["generate_password"])
	_, stateActive := generatePasswordFromValue(stateAttrs["generate_password"])
	explicitPassword := attrStringConfigured(planAttrs[pf.Attr])

	if planActive {
		if generatePasswordChanged(planAttrs["generate_password"], stateAttrs["generate_password"]) {
			pw, err := generatePasswordValue(ctx, planGen)
			if err != nil {
				return nil, err
			}
			field := passwordFieldFromSpec(pf, pw)
			return &field, nil
		}
		if idx := findServerFieldIndexForSpec(spec, currentFields, pf); idx >= 0 {
			field := currentFields[idx]
			return &field, nil
		}
		pw, err := generatePasswordValue(ctx, planGen)
		if err != nil {
			return nil, err
		}
		field := passwordFieldFromSpec(pf, pw)
		return &field, nil
	}
	if !explicitPassword && (stateActive || markerFound) {
		if idx := findServerFieldIndexForSpec(spec, currentFields, pf); idx >= 0 {
			field := currentFields[idx]
			return &field, nil
		}
	}
	return nil, nil
}

// mergeGeneratedPasswordIntoFields preserves or generates the target field
// for a generic op_item update.
func mergeGeneratedPasswordIntoFields(
	ctx context.Context,
	itemFields, currentFields []onepassword.ItemField,
	selector string,
	planGen generatePasswordModel,
	planActive, regenerate, explicitPassword, stateActive, markerFound bool,
) ([]onepassword.ItemField, error) {
	if selector == "" || (!planActive && !stateActive && !markerFound) {
		return itemFields, nil
	}
	remoteIdx, remoteErr := findSDKFieldTarget(currentFields, selector)
	if planActive && regenerate {
		return itemFields, nil
	}
	if planActive {
		if remoteErr == nil {
			return upsertSDKField(itemFields, currentFields[remoteIdx]), nil
		}
		pw, err := generatePasswordValue(ctx, planGen)
		if err != nil {
			return itemFields, err
		}
		if idx, err := findSDKFieldTarget(itemFields, selector); err == nil {
			itemFields[idx].Value = pw
			return itemFields, nil
		}
		return append(itemFields, onepassword.ItemField{
			ID:        selector,
			Title:     selector,
			FieldType: onepassword.ItemFieldTypeConcealed,
			Value:     pw,
		}), nil
	}
	if !explicitPassword && remoteErr == nil {
		return upsertSDKField(itemFields, currentFields[remoteIdx]), nil
	}
	return itemFields, nil
}

// upsertSDKField replaces the target field in fields or appends it.
func upsertSDKField(fields []onepassword.ItemField, target onepassword.ItemField) []onepassword.ItemField {
	for i := range fields {
		if fields[i].ID == target.ID {
			fields[i] = target
			return fields
		}
	}
	for i := range fields {
		if fields[i].ID != "" && fields[i].Title == target.Title {
			fields[i] = target
			return fields
		}
	}
	return append(fields, target)
}
