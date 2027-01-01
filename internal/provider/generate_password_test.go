// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"testing"

	"github.com/1password/onepassword-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	tfsdk "github.com/hashicorp/terraform-plugin-framework/types"
)

func testGeneratePasswordObject(t *testing.T, includeField bool, overrides map[string]attr.Value) tfsdk.Object {
	t.Helper()
	attrTypes := map[string]attr.Type{
		"mode":            tfsdk.StringType,
		"length":          tfsdk.Int64Type,
		"include_digits":  tfsdk.BoolType,
		"include_symbols": tfsdk.BoolType,
		"capitalize":      tfsdk.BoolType,
		"word_count":      tfsdk.Int64Type,
		"rotation":        tfsdk.Int64Type,
	}
	if includeField {
		attrTypes["field"] = tfsdk.StringType
	}
	attrs := map[string]attr.Value{
		"mode":            tfsdk.StringValue("random"),
		"length":          tfsdk.Int64Null(),
		"include_digits":  tfsdk.BoolNull(),
		"include_symbols": tfsdk.BoolNull(),
		"capitalize":      tfsdk.BoolNull(),
		"word_count":      tfsdk.Int64Null(),
		"rotation":        tfsdk.Int64Value(0),
	}
	if includeField {
		attrs["field"] = tfsdk.StringValue("password")
	}
	for k, v := range overrides {
		attrs[k] = v
	}
	obj, diags := tfsdk.ObjectValue(attrTypes, attrs)
	if diags.HasError() {
		t.Fatalf("building generate_password object: %s", diags.Errors())
	}
	return obj
}

func TestGeneratePasswordCategoriesAndSchema(t *testing.T) {
	ctx := context.Background()
	type want struct {
		attr    string
		fieldID string
	}
	expected := map[string]want{
		"item_login":           {"password", "password"},
		"item_password":        {"password", "password"},
		"item_database":        {"password", "password"},
		"item_server":          {"password", "password"},
		"item_email":           {"password", "pop_password"},
		"item_api_credentials": {"credential", "credential"},
		"item_router":          {"base_station_password", "password"},
		"item_crypto_wallet":   {"password", "password"},
	}
	supported := 0
	for _, spec := range categoryItemSpecs {
		pf, ok := spec.passwordField()
		wantSpec, wantOK := expected[spec.TypeName]
		if ok != wantOK {
			t.Errorf("%s: passwordField present=%t, want %t", spec.TypeName, ok, wantOK)
			continue
		}
		if !ok {
			continue
		}
		supported++
		if pf.Attr != wantSpec.attr {
			t.Errorf("%s: password field attr=%q, want %q", spec.TypeName, pf.Attr, wantSpec.attr)
		}
		if pf.FieldID != wantSpec.fieldID {
			t.Errorf("%s: password field ID=%q, want %q", spec.TypeName, pf.FieldID, wantSpec.fieldID)
		}
		if pf.Type != onepassword.ItemFieldTypeConcealed {
			t.Errorf("%s: password field %q type=%s, want Concealed", spec.TypeName, pf.Attr, pf.Type)
		}

		s := categoryItemSchema(spec)
		nested, hasGen := s.Attributes["generate_password"].(schema.SingleNestedAttribute)
		if !hasGen {
			t.Errorf("%s: schema missing generate_password", spec.TypeName)
			continue
		}
		if _, hasField := nested.Attributes["field"]; hasField {
			t.Errorf("%s: category generate_password should not expose field", spec.TypeName)
		}
		if _, hasMode := nested.Attributes["mode"]; !hasMode {
			t.Errorf("%s: generate_password missing mode", spec.TypeName)
		}
		if _, hasRotation := nested.Attributes["rotation"]; !hasRotation {
			t.Errorf("%s: generate_password missing rotation", spec.TypeName)
		}
		pwSchema, ok := s.Attributes[pf.Attr].(schema.StringAttribute)
		if !ok {
			t.Errorf("%s: target %q is not a StringAttribute", spec.TypeName, pf.Attr)
		} else if pwSchema.Computed {
			t.Errorf("%s: target %q must not be Computed (generated value is never state)", spec.TypeName, pf.Attr)
		}
	}
	if supported != len(expected) {
		t.Errorf("supported category resources = %d, want %d", supported, len(expected))
	}

	resp := &tfresource.SchemaResponse{}
	(&itemResource{}).Schema(ctx, tfresource.SchemaRequest{}, resp)
	nested, ok := resp.Schema.Attributes["generate_password"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("op_item schema missing generate_password")
	}
	if _, hasField := nested.Attributes["field"]; !hasField {
		t.Error("op_item generate_password missing field selector")
	}
	fieldSchema, ok := nested.Attributes["field"].(schema.StringAttribute)
	if !ok || !fieldSchema.Optional {
		t.Error("op_item generate_password.field must be Optional")
	}
}

func TestGeneratePasswordFromValueAndGenerate(t *testing.T) {
	ctx := context.Background()
	obj := testGeneratePasswordObject(t, true, map[string]attr.Value{"length": tfsdk.Int64Value(20)})
	m, ok := generatePasswordFromValue(obj)
	if !ok {
		t.Fatal("generatePasswordFromValue returned false")
	}
	if m.Rotation.ValueInt64() != 0 {
		t.Errorf("rotation = %d, want 0", m.Rotation.ValueInt64())
	}
	if got := generatePasswordSelector(m); got != "password" {
		t.Errorf("selector = %q, want password", got)
	}
	pw, err := generatePasswordValue(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(pw) != 20 {
		t.Errorf("generated password length = %d, want 20", len(pw))
	}

	pin, ok := generatePasswordFromValue(testGeneratePasswordObject(t, false, map[string]attr.Value{"mode": tfsdk.StringValue("pin")}))
	if !ok {
		t.Fatal("pin generatePasswordFromValue returned false")
	}
	pinPassword, err := generatePasswordValue(ctx, pin)
	if err != nil {
		t.Fatal(err)
	}
	if len(pinPassword) != 6 {
		t.Errorf("pin length = %d, want 6", len(pinPassword))
	}
}

func TestGeneratePasswordChanged(t *testing.T) {
	gen0 := testGeneratePasswordObject(t, false, nil)
	gen1 := testGeneratePasswordObject(t, false, map[string]attr.Value{"rotation": tfsdk.Int64Value(1)})
	if generatePasswordChanged(gen0, gen0) {
		t.Error("identical generate_password blocks reported changed")
	}
	if !generatePasswordChanged(gen1, gen0) {
		t.Error("rotation change not reported changed")
	}
	nullGen := tfsdk.ObjectNull(map[string]attr.Type{"mode": tfsdk.StringType})
	if !generatePasswordChanged(gen0, nullGen) {
		t.Error("adding generate_password not reported changed")
	}
	if !generatePasswordChanged(nullGen, gen0) {
		t.Error("removing generate_password not reported changed")
	}
}

func TestCategoryStateHidesGeneratedPassword(t *testing.T) {
	ctx := context.Background()
	spec := mustSpec(t, "item_login")
	r := &categoryItemResource{spec: spec}
	item := onepassword.Item{
		ID: "i1", Title: "T", VaultID: "v1", Category: spec.Category,
		Fields: []onepassword.ItemField{
			{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: "s3cret"},
		},
	}

	attrs := nullAttrs(r.attrTypes())
	attrs["generate_password"] = testGeneratePasswordObject(t, false, nil)
	if diags := setCategoryStateFromItem(ctx, spec, attrs, item); diags.HasError() {
		t.Fatalf("state fill: %s", diags.Errors())
	}
	if !attrs["password"].IsNull() {
		t.Errorf("password = %v, want null when generate_password is set", attrs["password"])
	}

	plain := nullAttrs(r.attrTypes())
	if diags := setCategoryStateFromItem(ctx, spec, plain, item); diags.HasError() {
		t.Fatalf("state fill: %s", diags.Errors())
	}
	if got, ok := plain["password"].(tfsdk.String); !ok || got.ValueString() != "s3cret" {
		t.Errorf("password = %v, want s3cret without generate_password", plain["password"])
	}
}

func TestItemStateHidesGeneratedPassword(t *testing.T) {
	ctx := context.Background()
	data := itemResourceModel{Fields: tfsdk.ListNull(tfsdk.ObjectType{AttrTypes: itemFieldObjectAttrs()})}
	item := onepassword.Item{
		ID: "i1", Title: "T", VaultID: "v1", Category: onepassword.ItemCategoryLogin,
		Fields: []onepassword.ItemField{
			{ID: "username", Title: "username", FieldType: onepassword.ItemFieldTypeText, Value: "wendy"},
			{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: "s3cret"},
		},
	}
	if diags := setItemResourceState(ctx, &data, item, "password"); diags.HasError() {
		t.Fatalf("state fill: %s", diags.Errors())
	}
	var fields []itemFieldModel
	if diags := data.Fields.ElementsAs(ctx, &fields, false); diags.HasError() {
		t.Fatalf("decode fields: %s", diags.Errors())
	}
	if len(fields) != 2 {
		t.Fatalf("got %d fields, want 2", len(fields))
	}
	if fields[0].ID.ValueString() != "username" || fields[0].Value.ValueString() != "wendy" {
		t.Errorf("username field = %+v", fields[0])
	}
	if fields[1].ID.ValueString() != "password" || !fields[1].Value.IsNull() {
		t.Errorf("password field = %+v, want null state value", fields[1])
	}
}

func TestItemGeneratePasswordTargetValidation(t *testing.T) {
	base := func() []itemFieldModel {
		return []itemFieldModel{
			{
				ID: tfsdk.StringValue("pop_password"), Title: tfsdk.StringValue("password"),
				FieldType: tfsdk.StringValue("Concealed"), Value: tfsdk.StringNull(),
			},
			{
				ID: tfsdk.StringValue("smtp_password"), Title: tfsdk.StringValue("password"),
				FieldType: tfsdk.StringValue("Concealed"), Value: tfsdk.StringNull(),
			},
		}
	}

	fields := base()
	if idx, err := findItemFieldTarget(fields, "smtp_password"); err != nil || idx != 1 {
		t.Errorf("find by id = (%d, %v), want (1, nil)", idx, err)
	}
	if _, err := findItemFieldTarget(fields, "password"); err == nil {
		t.Error("expected ambiguous title match error")
	}

	fields = base()
	fields[0].FieldType = tfsdk.StringValue("Text")
	if _, err := validateItemGeneratePasswordTarget(fields, "pop_password", true); err == nil {
		t.Error("expected non-Concealed target error")
	}

	fields = base()
	fields[0].Value = tfsdk.StringValue("existing")
	if _, err := validateItemGeneratePasswordTarget(fields, "pop_password", true); err == nil {
		t.Error("expected existing-value conflict error")
	}

	fields = base()
	fields[0].Value = tfsdk.StringUnknown()
	if _, err := validateItemGeneratePasswordTarget(fields, "pop_password", true); err == nil {
		t.Error("expected unknown-value conflict error during config validation")
	}
	if _, err := validateItemGeneratePasswordTarget(fields, "pop_password", false); err != nil {
		t.Errorf("unknown computed placeholder should be allowed at runtime: %v", err)
	}
}

type fakePrivateData struct {
	data map[string][]byte
}

func (f *fakePrivateData) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return f.data[key], nil
}

func (f *fakePrivateData) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	if len(value) == 0 {
		delete(f.data, key)
		return nil
	}
	f.data[key] = append([]byte(nil), value...)
	return nil
}

func TestGeneratedPasswordMarker(t *testing.T) {
	ctx := context.Background()
	p := &fakePrivateData{data: map[string][]byte{}}
	if diags := writeGeneratedPasswordMarker(ctx, p, "password"); diags.HasError() {
		t.Fatalf("write marker: %s", diags.Errors())
	}
	marker, ok := readGeneratedPasswordMarker(ctx, p)
	if !ok || marker.Field != "password" {
		t.Fatalf("read marker = (%+v, %t), want password, true", marker, ok)
	}
	if diags := clearGeneratedPasswordMarker(ctx, p); diags.HasError() {
		t.Fatalf("clear marker: %s", diags.Errors())
	}
	if _, ok := readGeneratedPasswordMarker(ctx, p); ok {
		t.Error("marker still present after clear")
	}
}

func TestCategoryGeneratedPasswordFieldUpdate(t *testing.T) {
	ctx := context.Background()
	spec := mustSpec(t, "item_login")
	gen0 := testGeneratePasswordObject(t, false, map[string]attr.Value{"length": tfsdk.Int64Value(16)})
	gen1 := testGeneratePasswordObject(t, false, map[string]attr.Value{
		"length":   tfsdk.Int64Value(16),
		"rotation": tfsdk.Int64Value(1),
	})
	current := []onepassword.ItemField{
		{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: "existing-secret"},
	}

	planSame := map[string]attr.Value{"generate_password": gen0, "password": tfsdk.StringNull()}
	stateSame := map[string]attr.Value{"generate_password": gen0, "password": tfsdk.StringNull()}
	field, err := categoryGeneratedPasswordField(ctx, spec, planSame, stateSame, current, false)
	if err != nil {
		t.Fatal(err)
	}
	if field == nil || field.Value != "existing-secret" || field.ID != "password" {
		t.Fatalf("unchanged update field = %+v, want existing-secret on canonical field", field)
	}

	planRotated := map[string]attr.Value{"generate_password": gen1, "password": tfsdk.StringNull()}
	field, err = categoryGeneratedPasswordField(ctx, spec, planRotated, stateSame, current, false)
	if err != nil {
		t.Fatal(err)
	}
	if field == nil || field.Value == "existing-secret" || len(field.Value) != 16 || field.ID != "password" {
		t.Fatalf("rotated field = %+v, want a new 16-char value on canonical field", field)
	}

	planRemoved := map[string]attr.Value{
		"generate_password": tfsdk.ObjectNull(map[string]attr.Type{"mode": tfsdk.StringType}),
		"password":          tfsdk.StringNull(),
	}
	field, err = categoryGeneratedPasswordField(ctx, spec, planRemoved, stateSame, current, false)
	if err != nil {
		t.Fatal(err)
	}
	if field == nil || field.Value != "existing-secret" {
		t.Fatalf("removal update field = %+v, want existing password preserved", field)
	}

	planExplicit := map[string]attr.Value{
		"generate_password": tfsdk.ObjectNull(map[string]attr.Type{"mode": tfsdk.StringType}),
		"password":          tfsdk.StringValue("new-explicit"),
	}
	field, err = categoryGeneratedPasswordField(ctx, spec, planExplicit, stateSame, current, false)
	if err != nil {
		t.Fatal(err)
	}
	if field != nil {
		t.Fatalf("explicit password should not be overridden, got %+v", field)
	}
}

func TestMergeGeneratedPasswordIntoFields(t *testing.T) {
	ctx := context.Background()
	gen0, _ := generatePasswordFromValue(testGeneratePasswordObject(t, true, nil))
	current := []onepassword.ItemField{
		{ID: "username", Title: "username", FieldType: onepassword.ItemFieldTypeText, Value: "wendy"},
		{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: "existing-secret"},
	}
	itemFields := []onepassword.ItemField{
		{ID: "username", Title: "username", FieldType: onepassword.ItemFieldTypeText, Value: "wendy2"},
		{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: ""},
	}

	merged, err := mergeGeneratedPasswordIntoFields(
		ctx, itemFields, current, "password", gen0,
		true, false, false, false, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if merged[1].Value != "existing-secret" || merged[0].Value != "wendy2" {
		t.Fatalf("unchanged merge = %+v, want existing password + updated username", merged)
	}

	fresh := []onepassword.ItemField{
		{ID: "password", Title: "password", FieldType: onepassword.ItemFieldTypeConcealed, Value: "fresh-secret"},
	}
	merged, err = mergeGeneratedPasswordIntoFields(
		ctx, fresh, current, "password", gen0,
		true, true, false, false, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if merged[0].Value != "fresh-secret" {
		t.Fatalf("regenerated merge = %+v, want fresh-secret", merged)
	}

	itemFields[1].Value = ""
	merged, err = mergeGeneratedPasswordIntoFields(
		ctx, itemFields, current, "password", gen0,
		false, false, false, true, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if merged[1].Value != "existing-secret" {
		t.Fatalf("removal merge = %+v, want existing password preserved", merged)
	}
}
