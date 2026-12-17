// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/1password/onepassword-sdk-go"
	stringvalidator "github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	tfsdk "github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &environmentResource{}
	_ resource.ResourceWithConfigure   = &environmentResource{}
	_ resource.ResourceWithImportState = &environmentResource{}
)

// environmentNamePattern mirrors the SDK rule: a name must be non-empty and
// must not start or end with whitespace.
var environmentNamePattern = regexp.MustCompile(`^\S(?:.*\S)?$`)

func environmentNameValidator() validator.String {
	return stringvalidator.RegexMatches(environmentNamePattern, "must be non-empty and must not start or end with whitespace")
}

// environmentAttrs is the object type of one Environment in list attributes.
var environmentAttrs = map[string]attr.Type{
	"id":              tfsdk.StringType,
	"name":            tfsdk.StringType,
	"content_version": tfsdk.Int64Type,
	"created_at":      tfsdk.StringType,
	"updated_at":      tfsdk.StringType,
}

// isEnvironmentNotFound matches the SDK's errors for a missing Environment
// ("environment couldn't be found") or secret ("no secret with the provided
// name was found in the Environment"), plus the generic not-found wording.
func isEnvironmentNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return isNotFound(err) ||
		strings.Contains(msg, "couldn't be found") ||
		strings.Contains(msg, "no secret with the provided name was found")
}

// formatTime renders a timestamp as RFC 3339, or null when it is unset.
func formatTime(t time.Time) tfsdk.String {
	if t.IsZero() {
		return tfsdk.StringNull()
	}
	return tfsdk.StringValue(t.UTC().Format(time.RFC3339))
}

func NewEnvironmentResource() resource.Resource {
	return &environmentResource{}
}

type environmentResource struct {
	client *onepassword.Client
}

type environmentResourceModel struct {
	ID             tfsdk.String `tfsdk:"id"`
	Name           tfsdk.String `tfsdk:"name"`
	ContentVersion tfsdk.Int64  `tfsdk:"content_version"`
	CreatedAt      tfsdk.String `tfsdk:"created_at"`
	UpdatedAt      tfsdk.String `tfsdk:"updated_at"`
}

func (r *environmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (r *environmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *environmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a 1Password Environment (beta). Manage its secrets with `op_environment_secret`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Environment ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment name. Must be non-empty and must not start or end with whitespace.",
				Validators:          []validator.String{environmentNameValidator()},
			},
			"content_version": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Environment content version, incremented on secret changes.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the Environment was created (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the Environment was last updated (RFC 3339, UTC).",
			},
		},
	}
}

func (r *environmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data environmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	env, err := r.client.Environments().Create(ctx, data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating Environment",
			fmt.Sprintf("creating Environment (%s): %s", data.Name.ValueString(), err),
		)
		return
	}

	setEnvironmentState(&data, env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data environmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Get accepts an ID or a name, so an import by name resolves to the real ID here.
	env, err := r.client.Environments().Get(ctx, data.ID.ValueString())
	if isEnvironmentNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading Environment",
			fmt.Sprintf("reading Environment (%s): %s", data.ID.ValueString(), err),
		)
		return
	}

	setEnvironmentState(&data, env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *environmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state environmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	env, err := r.client.Environments().Edit(ctx, state.ID.ValueString(), plan.Name.ValueString())
	if isEnvironmentNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating Environment",
			fmt.Sprintf("updating Environment (%s): %s", state.ID.ValueString(), err),
		)
		return
	}

	setEnvironmentState(&plan, env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *environmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data environmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Environments().Delete(ctx, data.ID.ValueString())
	if isEnvironmentNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting Environment",
			fmt.Sprintf("deleting Environment (%s): %s", data.ID.ValueString(), err),
		)
	}
}

// ImportState accepts an Environment ID or name.
func (r *environmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setEnvironmentState(data *environmentResourceModel, env onepassword.Environment) {
	data.ID = tfsdk.StringValue(env.ID)
	data.Name = tfsdk.StringValue(env.Name)
	data.ContentVersion = tfsdk.Int64Value(int64(env.ContentVersion))
	data.CreatedAt = formatTime(env.CreatedAt)
	data.UpdatedAt = formatTime(env.UpdatedAt)
}
