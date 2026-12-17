// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/1password/onepassword-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	stringvalidator "github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	tfsdk "github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &environmentSecretResource{}
	_ resource.ResourceWithConfigure   = &environmentSecretResource{}
	_ resource.ResourceWithImportState = &environmentSecretResource{}
)

// environmentSecretNamePattern is the SDK's rule for secret names.
var environmentSecretNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func environmentSecretNameValidator() validator.String {
	return stringvalidator.RegexMatches(environmentSecretNamePattern, "must match [a-zA-Z_][a-zA-Z0-9_]*")
}

// privateKeyImported marks state created by ImportState so the next Read
// fills in `value`, which is otherwise only refreshed when already managed.
const privateKeyImported = "imported"

func NewEnvironmentSecretResource() resource.Resource {
	return &environmentSecretResource{}
}

type environmentSecretResource struct {
	client *onepassword.Client
}

type environmentSecretResourceModel struct {
	ID             tfsdk.String `tfsdk:"id"`
	EnvironmentID  tfsdk.String `tfsdk:"environment_id"`
	Name           tfsdk.String `tfsdk:"name"`
	Value          tfsdk.String `tfsdk:"value"`
	ValueWO        tfsdk.String `tfsdk:"value_wo"`
	ValueWOVersion tfsdk.Int64  `tfsdk:"value_wo_version"`
	Concealed      tfsdk.Bool   `tfsdk:"concealed"`
}

func environmentSecretID(environmentID, name string) string {
	return environmentID + "/" + name
}

// parseEnvironmentSecretID splits an `<environment_id>/<name>` import ID.
func parseEnvironmentSecretID(id string) (string, string, error) {
	envID, name, ok := strings.Cut(id, "/")
	if !ok || envID == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("expected import ID in the form <environment_id>/<secret_name>, got %q", id)
	}
	return envID, name, nil
}

func (r *environmentSecretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_secret"
}

func (r *environmentSecretResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*onepassword.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *onepassword.Client, got: %T.", req.ProviderData),
		)
		return
	}
	r.client = client
}

func (r *environmentSecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one secret in a 1Password Environment (beta). " +
			"Set the value with `value` (stored in state, marked sensitive) or with the write-only `value_wo` " +
			"(Terraform 1.11+, never stored; bump `value_wo_version` to push a new value).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`<environment_id>/<name>`.",
			},
			"environment_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the Environment that holds the secret. Changing it replaces the secret.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Secret name, e.g. `DATABASE_URL`. Must match `[a-zA-Z_][a-zA-Z0-9_]*`. Renaming is done in place.",
				Validators:          []validator.String{environmentSecretNameValidator()},
			},
			"value": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret value. Stored in state. Conflicts with `value_wo`.",
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRoot("value_wo")),
				},
			},
			"value_wo": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only secret value, never stored in state or plan (Terraform 1.11+). Changes are only sent when `value_wo_version` changes. Conflicts with `value`.",
			},
			"value_wo_version": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Change this to send the current `value_wo` to 1Password.",
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("value_wo")),
				},
			},
			"concealed": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the value is concealed in 1Password. Defaults to `true`.",
			},
		},
	}
}

func (r *environmentSecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config environmentSecretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := onepassword.CreateEnvironmentSecretInput{
		Name:      plan.Name.ValueString(),
		Concealed: plan.Concealed.ValueBoolPointer(),
	}
	switch {
	case !plan.Value.IsNull():
		input.Value = plan.Value.ValueStringPointer()
	case !config.ValueWO.IsNull():
		input.Value = config.ValueWO.ValueStringPointer()
	}

	secret, err := r.client.Environments().CreateSecret(ctx, plan.EnvironmentID.ValueString(), input)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating Environment secret",
			fmt.Sprintf("creating secret (%s) in Environment (%s): %s", plan.Name.ValueString(), plan.EnvironmentID.ValueString(), err),
		)
		return
	}

	plan.ID = tfsdk.StringValue(environmentSecretID(plan.EnvironmentID.ValueString(), secret.Name))
	plan.Name = tfsdk.StringValue(secret.Name)
	plan.Concealed = tfsdk.BoolValue(secret.Concealed)
	plan.ValueWO = tfsdk.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *environmentSecretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data environmentSecretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	envID, name := data.EnvironmentID.ValueString(), data.Name.ValueString()
	secret, err := r.client.Environments().GetSecret(ctx, envID, name, true)
	if isEnvironmentNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading Environment secret",
			fmt.Sprintf("reading secret (%s) in Environment (%s): %s", name, envID, err),
		)
		return
	}

	imported, diags := req.Private.GetKey(ctx, privateKeyImported)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = tfsdk.StringValue(environmentSecretID(envID, secret.Name))
	data.Name = tfsdk.StringValue(secret.Name)
	data.Concealed = tfsdk.BoolValue(secret.Concealed)
	// Only track `value` when it is managed through state; a secret set via
	// `value_wo` must never have its value written to state.
	if !data.Value.IsNull() || len(imported) > 0 {
		data.Value = tfsdk.StringValue(secret.Value)
	}
	if len(imported) > 0 {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, privateKeyImported, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentSecretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config environmentSecretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := environmentSecretEditInput(plan, state, config)
	envID := state.EnvironmentID.ValueString()
	if input.Name != nil || input.Value != nil || input.Concealed != nil {
		secret, err := r.client.Environments().EditSecret(ctx, envID, state.Name.ValueString(), input)
		if isEnvironmentNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		if err != nil {
			resp.Diagnostics.AddError(
				"Error updating Environment secret",
				fmt.Sprintf("updating secret (%s) in Environment (%s): %s", state.Name.ValueString(), envID, err),
			)
			return
		}
		plan.Name = tfsdk.StringValue(secret.Name)
		plan.Concealed = tfsdk.BoolValue(secret.Concealed)
	}

	plan.ID = tfsdk.StringValue(environmentSecretID(envID, plan.Name.ValueString()))
	plan.ValueWO = tfsdk.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// environmentSecretEditInput sends only what changed between state and plan.
// The write-only value is sent only when value_wo_version changes.
func environmentSecretEditInput(plan, state, config environmentSecretResourceModel) onepassword.EditEnvironmentSecretInput {
	var input onepassword.EditEnvironmentSecretInput
	if !plan.Name.Equal(state.Name) {
		input.Name = plan.Name.ValueStringPointer()
	}
	switch {
	case !plan.Value.IsNull() && !plan.Value.Equal(state.Value):
		input.Value = plan.Value.ValueStringPointer()
	case !config.ValueWO.IsNull() && !plan.ValueWOVersion.Equal(state.ValueWOVersion):
		input.Value = config.ValueWO.ValueStringPointer()
	}
	if !plan.Concealed.IsUnknown() && !plan.Concealed.Equal(state.Concealed) {
		input.Concealed = plan.Concealed.ValueBoolPointer()
	}
	return input
}

func (r *environmentSecretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data environmentSecretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Environments().DeleteSecret(ctx, data.EnvironmentID.ValueString(), data.Name.ValueString())
	if isEnvironmentNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting Environment secret",
			fmt.Sprintf("deleting secret (%s) in Environment (%s): %s", data.Name.ValueString(), data.EnvironmentID.ValueString(), err),
		)
	}
}

// ImportState accepts `<environment_id>/<secret_name>`.
func (r *environmentSecretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	envID, name, err := parseEnvironmentSecretID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), envID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, privateKeyImported, []byte(`true`))...)
}
