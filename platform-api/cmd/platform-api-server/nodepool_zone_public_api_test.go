package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-logr/logr"

	"github.com/openshift-online/gecko/orlop/pkg/apiserver/conversion"
	"github.com/openshift-online/gecko/orlop/pkg/apiserver/handlers"
	pkgschema "github.com/openshift-online/gecko/orlop/pkg/apiserver/schema"
	"github.com/openshift-online/gecko/orlop/pkg/apiserver/storage/memory"
	privatev1 "github.com/openshift-online/gecko/platform-api/api/private/v1"
	publicv1 "github.com/openshift-online/gecko/platform-api/api/public/v1"

	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	structuralschema "k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"sigs.k8s.io/yaml"
)

// nodepoolSchemaProcessor builds a schema processor from the public NodePool
// schema, mirroring the API-server test helper in api/private/v1.
func nodepoolSchemaProcessor(t *testing.T) *pkgschema.Processor {
	t.Helper()
	var propsV1 apiextv1.JSONSchemaProps
	if err := yaml.Unmarshal([]byte(publicv1.NodePoolSchemaYAML), &propsV1); err != nil {
		t.Fatal(err)
	}
	var props apiext.JSONSchemaProps
	if err := apiextv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(&propsV1, &props, nil); err != nil {
		t.Fatal(err)
	}
	structural, err := structuralschema.NewStructural(&props)
	if err != nil {
		t.Fatal(err)
	}
	processor, err := pkgschema.NewProcessor(structural, &props)
	if err != nil {
		t.Fatal(err)
	}
	return processor
}

// TestNodePoolZoneValidationPublicAPI drives the public create and update
// endpoints with the production nodePoolZoneValidator wired through
// SetValidatorDeps, as main.go does.
func TestNodePoolZoneValidationPublicAPI(t *testing.T) {
	scheme := getPrivateScheme()
	publicScheme := runtime.NewScheme()
	if err := publicv1.AddToScheme(publicScheme); err != nil {
		t.Fatal(err)
	}
	privatev1.SetValidatorDeps(privatev1.ValidatorDeps{ValidateNodePoolZone: newNodePoolZoneValidator("us-east1", nil).Validate})
	t.Cleanup(func() { privatev1.SetValidatorDeps(privatev1.ValidatorDeps{}) })

	gvk := privatev1.GroupVersion.WithKind("NodePool")
	store := memory.NewMemoryStore("nodepools", scheme, gvk)
	converter := conversion.NewConverter(publicScheme, scheme, "")
	handler := handlers.NewConvertingResourceHandler(store, nodepoolSchemaProcessor(t), converter, gvk, "nodepools", publicScheme, scheme, nil, logr.Discard())
	router := chi.NewRouter()
	base := "/apis/gcp.managed.openshift.io/v1/namespaces/customer/nodepools"
	router.Post(base, handler.Create)
	router.Put(base+"/{name}", handler.Update)

	pool := func(zone string) publicv1.NodePool {
		var gcp *publicv1.GCPNodePoolPlatform
		if zone != "" {
			gcp = &publicv1.GCPNodePoolPlatform{MachineType: "n2-standard-4", Zone: zone, Subnet: "workers"}
		}
		return publicv1.NodePool{
			TypeMeta:   metav1.TypeMeta{APIVersion: gvk.GroupVersion().String(), Kind: "NodePool"},
			ObjectMeta: metav1.ObjectMeta{Name: "workers"},
			Spec: publicv1.NodePoolSpec{
				ClusterID: "example", Release: publicv1.NodePoolReleaseSpec{Version: "5.0.4", ChannelGroup: "stable"},
				Platform: publicv1.NodePoolPlatformSpec{Type: "GCP", GCP: gcp},
			},
		}
	}
	request := func(method, name, zone string) *httptest.ResponseRecorder {
		t.Helper()
		pool := pool(zone)
		pool.Name = name
		data, err := json.Marshal(pool)
		if err != nil {
			t.Fatal(err)
		}
		path := base
		if method == http.MethodPut {
			path += "/" + name
		}
		req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	// The AWS-style zone passes the schema format rule; the platform region
	// check rejects it with a Status body, and nothing is stored.
	response := request(http.MethodPost, "workers", "us-east-1-a")
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "is not in the platform's region") {
		t.Fatalf("status=%d body=%s, want 400 with the platform region message", response.Code, response.Body.String())
	}
	if _, err := store.Get(t.Context(), "customer", "workers"); !apierrors.IsNotFound(err) {
		t.Fatalf("rejected NodePool must not be stored, get error = %v", err)
	}

	// An in-region zone is created, and its zone is immutable afterwards.
	if response := request(http.MethodPost, "workers", "us-east1-b"); response.Code != http.StatusCreated {
		t.Fatalf("create us-east1-b: status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPut, "workers", "us-east1-c"); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "zone is immutable") {
		t.Fatalf("zone change: status=%d body=%s, want the immutability rejection", response.Code, response.Body.String())
	}

	// A pool created without platform.gcp can have its zone set later; the
	// zone-adding update runs the same validation as create.
	if response := request(http.MethodPost, "bare", ""); response.Code != http.StatusCreated {
		t.Fatalf("create bare: status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPut, "bare", "us-east-1-a"); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "is not in the platform's region") {
		t.Fatalf("zone-adding update: status=%d body=%s, want 400 with the platform region message", response.Code, response.Body.String())
	}
}
