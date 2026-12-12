// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/1password/onepassword-sdk-go"
	stringvalidator "github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &environmentSecretsDataSource{}
)

func NewEnvironmentSecretsDataSource() datasource.DataSource {
	return &environmentSecretsDataSource{}
}

type environmentSecretsDataSource struct {
	client *onepassword.Client
}

type environmentSecretsDataSourceModel struct {
	Environment types.String `tfsdk:"environment"`
	Reveal      types.Bool   `tfsdk:"reveal"`
	Secrets     types.List   `tfsdk:"secrets"`
}

var environmentSecretAttrs = map[string]attr.Type{
	"name":      types.StringType,
	"value":     types.StringType,
	"concealed": types.BoolType,
}

func (d *environmentSecretsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_secrets"
}

func (d *environmentSecretsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*onepassword.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *onepassword.Client, got: %T.", req.ProviderData),
		)
		return
	}
	d.client = client
}

func (d *environmentSecretsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the secrets in a 1Password Environment (beta). Values are sensitive and stored in state; " +
			"use the `op_environment_secret` ephemeral resource to read a value without persisting it.",
		Attributes: map[string]schema.Attribute{
			"environment": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment ID or name. A name matching more than one Environment is an error.",
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"reveal": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Return the values of concealed secrets. Defaults to `true`; when `false`, concealed values are withheld.",
			},
			"secrets": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Secrets in the Environment.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Secret name."},
						"value":     schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Secret value."},
						"concealed": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the value is concealed."},
					},
				},
			},
		},
	}
}

func (d *environmentSecretsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data environmentSecretsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	reveal := data.Reveal.IsNull() || data.Reveal.ValueBool()
	secrets, err := d.client.Environments().ListSecrets(ctx, data.Environment.ValueString(), reveal)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error listing Environment secrets",
			fmt.Sprintf("listing secrets in Environment (%s): %s", data.Environment.ValueString(), err),
		)
		return
	}

	objType := types.ObjectType{AttrTypes: environmentSecretAttrs}
	objects := make([]attr.Value, 0, len(secrets))
	for _, s := range secrets {
		obj, diags := types.ObjectValue(environmentSecretAttrs, map[string]attr.Value{
			"name":      types.StringValue(s.Name),
			"value":     types.StringValue(s.Value),
			"concealed": types.BoolValue(s.Concealed),
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		objects = append(objects, obj)
	}

	list, diags := types.ListValue(objType, objects)
	resp.Diagnostics.Append(diags...)
	data.Secrets = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
