package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func TestKeepControllerBoolPlanModifier(t *testing.T) {
	cases := map[string]struct {
		config   types.Bool
		state    types.Bool
		expected types.Bool
	}{
		"written in configuration is planned as written": {
			config:   types.BoolValue(true),
			state:    types.BoolValue(false),
			expected: types.BoolValue(true),
		},
		"omitted on an update keeps the prior value": {
			config:   types.BoolNull(),
			state:    types.BoolValue(true),
			expected: types.BoolValue(true),
		},
		"omitted on a create is unknown": {
			config:   types.BoolNull(),
			state:    types.BoolNull(),
			expected: types.BoolUnknown(),
		},
		"omitted with no value left is unknown": {
			config:   types.BoolNull(),
			state:    types.BoolUnknown(),
			expected: types.BoolUnknown(),
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := planmodifier.BoolResponse{PlanValue: tc.config}
			keepControllerBool{}.PlanModifyBool(t.Context(), planmodifier.BoolRequest{
				ConfigValue: tc.config,
				StateValue:  tc.state,
			}, &resp)
			assert.Equal(t, tc.expected, resp.PlanValue)
		})
	}
}
