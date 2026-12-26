package telemetry

import "testing"

func TestOTELServiceNameOverridesTheBinaryName(t *testing.T) {
	for env, want := range map[string]string{"": "binary", "from-chart": "from-chart"} {
		t.Setenv("OTEL_SERVICE_NAME", env)
		res, err := newResource("binary", "1.2.3")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := res.Set().Value("service.name")
		if got.AsString() != want {
			t.Errorf("OTEL_SERVICE_NAME=%q: service.name = %q, want %q", env, got.AsString(), want)
		}
	}
}
