package provider

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lucavb/terraform-provider-netgear-plus/internal/cfg"
	"github.com/lucavb/terraform-provider-netgear-plus/internal/client"
	"github.com/lucavb/terraform-provider-netgear-plus/internal/model"
)

func basePoEPorts() []poeConfigPortModel {
	ports := make([]poeConfigPortModel, 0, portConfigPortCount)
	for port := 1; port <= portConfigPortCount; port++ {
		ports = append(ports, poeConfigPortModel{
			Port:           types.Int64Value(int64(port)),
			Enabled:        types.BoolValue(true),
			Priority:       types.StringValue("low"),
			PowerMode:      types.StringValue("802.3at"),
			PowerLimitType: types.StringValue("user"),
			PowerLimit:     types.Float64Null(),
			DetectionType:  types.StringValue("ieee802"),
		})
	}
	return ports
}

func TestExpandPoEConfigs(t *testing.T) {
	t.Run("class limit type with omitted power_limit succeeds", func(t *testing.T) {
		ports := basePoEPorts()
		ports[0].PowerLimitType = types.StringValue("class")
		ports[0].PowerLimit = types.Float64Null()

		got, err := expandPoEConfigs(poeConfigResourceModel{Ports: ports})
		if err != nil {
			t.Fatalf("expandPoEConfigs() error = %v", err)
		}
		if got[1].PowerLimitType != "class" {
			t.Errorf("port 1 PowerLimitType = %q, want class", got[1].PowerLimitType)
		}
		if got[2].PowerLimit != 30.0 {
			t.Errorf("port 2 default user PowerLimit = %.1f, want 30.0", got[2].PowerLimit)
		}
	})

	t.Run("class limit type rejects explicit power_limit", func(t *testing.T) {
		ports := basePoEPorts()
		ports[0].PowerLimitType = types.StringValue("class")
		ports[0].PowerLimit = types.Float64Value(15.4)

		if _, err := expandPoEConfigs(poeConfigResourceModel{Ports: ports}); err == nil {
			t.Fatal("expected error when power_limit is set with power_limit_type=class")
		}
	})

	t.Run("802.3af enforces 15.4W max and default", func(t *testing.T) {
		ports := basePoEPorts()
		ports[0].PowerMode = types.StringValue("802.3af")
		ports[0].PowerLimit = types.Float64Null()

		got, err := expandPoEConfigs(poeConfigResourceModel{Ports: ports})
		if err != nil {
			t.Fatalf("expandPoEConfigs() error = %v", err)
		}
		if got[1].PowerLimit != 15.4 {
			t.Errorf("port 1 default 802.3af PowerLimit = %.1f, want 15.4", got[1].PowerLimit)
		}

		ports[0].PowerLimit = types.Float64Value(20.0)
		if _, err := expandPoEConfigs(poeConfigResourceModel{Ports: ports}); err == nil {
			t.Fatal("expected error for 802.3af power_limit > 15.4")
		}
	})

	t.Run("duplicate port rejected", func(t *testing.T) {
		ports := basePoEPorts()
		ports[7].Port = types.Int64Value(1)
		if _, err := expandPoEConfigs(poeConfigResourceModel{Ports: ports}); err == nil {
			t.Fatal("expected error for duplicate port")
		}
	})
}

type fakePoEDriver struct {
	poe map[int]model.PoEPortConfig
}

func (f *fakePoEDriver) Login(context.Context) error                                    { return nil }
func (f *fakePoEDriver) Logout(context.Context) error                                   { return nil }
func (f *fakePoEDriver) ReadSwitchFacts(context.Context) (model.SwitchFacts, error)     { return model.SwitchFacts{}, nil }
func (f *fakePoEDriver) ReadVLANState(context.Context) (model.VLANState, error)         { return model.VLANState{}, nil }
func (f *fakePoEDriver) ApplyVLANState(context.Context, model.VLANState) error          { return nil }
func (f *fakePoEDriver) ReadConfig(context.Context) (*cfg.Config, error)                { return nil, nil }
func (f *fakePoEDriver) RestoreConfigAndWait(context.Context, []byte, time.Duration) error { return nil }
func (f *fakePoEDriver) ShouldInvalidateSession(error) bool                             { return false }

func (f *fakePoEDriver) ReadPoEConfigs(context.Context) (map[int]model.PoEPortConfig, error) {
	out := make(map[int]model.PoEPortConfig, len(f.poe))
	for k, v := range f.poe {
		out[k] = v
	}
	return out, nil
}

func (f *fakePoEDriver) ApplyPoEConfigs(_ context.Context, desired map[int]model.PoEPortConfig) error {
	for port, cfg := range desired {
		cur := f.poe[port]
		if cfg.PowerLimitType != "user" {
			cfg.PowerLimit = cur.PowerLimit
		}
		f.poe[port] = cfg
	}
	return nil
}

func TestPoEConfigResourceApplyAndRead(t *testing.T) {
	ctx := context.Background()
	initial := make(map[int]model.PoEPortConfig, portConfigPortCount)
	for port := 1; port <= portConfigPortCount; port++ {
		initial[port] = model.PoEPortConfig{
			Port:           port,
			Enabled:        true,
			Priority:       "low",
			PowerMode:      "802.3at",
			PowerLimitType: "user",
			PowerLimit:     15.4,
			DetectionType:  "ieee802",
		}
	}
	drv := &fakePoEDriver{poe: initial}

	res := &poeConfigResource{
		data: &providerData{
			config: client.Config{
				Host:  "192.0.2.10",
				Model: client.ModelGS308EPP,
			},
			driverFactory: func(client.Config) (client.Driver, error) {
				return drv, nil
			},
		},
	}

	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	ports := basePoEPorts()
	ports[0].PowerLimitType = types.StringValue("class")
	ports[0].PowerLimit = types.Float64Unknown()
	ports[4].Enabled = types.BoolValue(false)
	ports[4].Priority = types.StringValue("high")
	ports[4].PowerLimit = types.Float64Value(15.4)

	plan := poeConfigResourceModel{
		ID:    types.StringUnknown(),
		Ports: ports,
	}

	var createResp resource.CreateResponse
	createResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.apply(ctx, plan, &createResp.State, &createResp.Diagnostics)
	if createResp.Diagnostics.HasError() {
		t.Fatalf("apply() diagnostics = %v", createResp.Diagnostics)
	}

	var got poeConfigResourceModel
	if diags := createResp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("State.Get() diagnostics = %v", diags)
	}
	if got.ID.ValueString() != "gs308epp@192.0.2.10" {
		t.Errorf("ID = %q, want gs308epp@192.0.2.10", got.ID.ValueString())
	}
	if got.Ports[0].PowerLimitType.ValueString() != "class" || got.Ports[0].PowerLimit.ValueFloat64() != 15.4 {
		t.Errorf("port 1 = %+v, want class with preserved 15.4W", got.Ports[0])
	}
	if got.Ports[4].Enabled.ValueBool() || got.Ports[4].Priority.ValueString() != "high" {
		t.Errorf("port 5 = %+v, want disabled + high priority", got.Ports[4])
	}
}

func TestPoEConfigResourceUnsupportedModel(t *testing.T) {
	ctx := context.Background()
	res := &poeConfigResource{
		data: &providerData{
			config: client.Config{
				Host:  "192.0.2.10",
				Model: client.ModelGS108Ev3,
			},
		},
	}

	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema}

	var readResp resource.ReadResponse
	readResp.State = state
	res.Read(ctx, resource.ReadRequest{State: state}, &readResp)
	if !readResp.Diagnostics.HasError() {
		t.Fatal("expected unsupported model error for gs108ev3")
	}
}

func TestHTTPPortConfigsToModel(t *testing.T) {
	in := map[int]model.PortConfig{
		1: {
			Port:        1,
			Enabled:     true,
			FlowControl: true,
			IngressRate: "128m",
			EgressRate:  "none",
		},
	}
	got, err := httpPortConfigsToModel(in)
	if err != nil {
		t.Fatalf("httpPortConfigsToModel() error = %v", err)
	}
	if !got[1].Enabled || !got[1].FlowControl {
		t.Errorf("unexpected port 1 model: %+v", got[1])
	}
}
