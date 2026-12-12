// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/1password/onepassword-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &environmentsDataSource{}
)

func NewEnvironmentsDataSource() datasource.DataSource {
	return &environmentsDataSource{}
}

type environmentsDataSource struct {
	client *onepassword.Client
}

type environmentsDataSourceModel struct {
	Environments types.List `tfsdk:"environments"`
}

func (d *environmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environments"
}

func (d *environmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *environmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all 1Password Environments (beta) accessible to the configured credentials.",
		Attributes: map[string]schema.Attribute{
			"environments": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "List of accessible Environments.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Computed: true, MarkdownDescription: "Environment ID."},
						"name":            schema.StringAttribute{Computed: true, MarkdownDescription: "Environment name."},
						"content_version": schema.Int64Attribute{Computed: true, MarkdownDescription: "Environment content version."},
						"created_at":      schema.StringAttribute{Computed: true, MarkdownDescription: "Creation time (RFC 3339, UTC)."},
						"updated_at":      schema.StringAttribute{Computed: true, MarkdownDescription: "Last update time (RFC 3339, UTC)."},
					},
				},
			},
		},
	}
}

func (d *environmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data environmentsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	envs, err := d.client.Environments().List(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error listing Environments",
			fmt.Sprintf("listing Environments: %s", err),
		)
		return
	}

	objType := types.ObjectType{AttrTypes: environmentAttrs}
	objects := make([]attr.Value, 0, len(envs))
	for _, env := range envs {
		obj, diags := types.ObjectValue(environmentAttrs, map[string]attr.Value{
			"id":              types.StringValue(env.ID),
			"name":            types.StringValue(env.Name),
			"content_version": types.Int64Value(int64(env.ContentVersion)),
			"created_at":      formatTime(env.CreatedAt),
			"updated_at":      formatTime(env.UpdatedAt),
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		objects = append(objects, obj)
	}

	list, diags := types.ListValue(objType, objects)
	resp.Diagnostics.Append(diags...)
	data.Environments = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
