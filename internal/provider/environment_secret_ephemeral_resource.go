// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/1password/onepassword-sdk-go"
	stringvalidator "github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	tfsdk "github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ ephemeral.EphemeralResourceWithConfigure = &environmentSecretEphemeralResource{}
)

func NewEnvironmentSecretEphemeralResource() ephemeral.EphemeralResource {
	return &environmentSecretEphemeralResource{}
}

type environmentSecretEphemeralResource struct {
	client *onepassword.Client
}

type environmentSecretEphemeralResourceModel struct {
	Environment tfsdk.String `tfsdk:"environment"`
	Name        tfsdk.String `tfsdk:"name"`
	Value       tfsdk.String `tfsdk:"value"`
	Concealed   tfsdk.Bool   `tfsdk:"concealed"`
}

func (r *environmentSecretEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_secret"
}

func (r *environmentSecretEphemeralResource) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*onepassword.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Ephemeral Resource Configure Type",
			fmt.Sprintf("Expected *onepassword.Client, got: %T.", req.ProviderData),
		)
		return
	}
	r.client = client
}

func (r *environmentSecretEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one secret from a 1Password Environment (beta) at apply time. The value is never persisted to state or plan.",
		Attributes: map[string]schema.Attribute{
			"environment": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment ID or name. A name matching more than one Environment is an error.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Secret name.",
				Validators:          []validator.String{environmentSecretNameValidator()},
			},
			"value": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The secret value. Never persisted to state.",
			},
			"concealed": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the value is concealed in 1Password.",
			},
		},
	}
}

func (r *environmentSecretEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var data environmentSecretEphemeralResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	secret, err := r.client.Environments().GetSecret(ctx, data.Environment.ValueString(), data.Name.ValueString(), true)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading Environment secret",
			fmt.Sprintf("reading secret (%s) in Environment (%s): %s", data.Name.ValueString(), data.Environment.ValueString(), err),
		)
		return
	}

	data.Value = tfsdk.StringValue(secret.Value)
	data.Concealed = tfsdk.BoolValue(secret.Concealed)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &data)...)
}
