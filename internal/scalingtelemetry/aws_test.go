// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package scalingtelemetry

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"lvx-deploy/internal/servicescaling"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type storedObject struct {
	data []byte
	etag string
}

type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]storedObject
	serial  int
}

func (f *fakeS3) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := aws.ToString(in.Key)
	old, exists := f.objects[key]
	if (in.IfNoneMatch != nil && exists) || (in.IfMatch != nil && (!exists || *in.IfMatch != old.etag)) {
		return nil, &smithy.GenericAPIError{Code: "PreconditionFailed"}
	}
	body, err := io.ReadAll(in.Body)
	if err != nil {
		return nil, err
	}
	f.serial++
	f.objects[key] = storedObject{data: body, etag: fmt.Sprintf("etag-%d", f.serial)}
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeS3) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	object, exists := f.objects[aws.ToString(in.Key)]
	if !exists {
		return nil, &smithy.GenericAPIError{Code: "NoSuchKey"}
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(object.data)), ETag: aws.String(object.etag)}, nil
}

type fakeTargets struct{ ids []string }

func (f fakeTargets) DescribeTargetHealth(context.Context, *elasticloadbalancingv2.DescribeTargetHealthInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error) {
	out := &elasticloadbalancingv2.DescribeTargetHealthOutput{}
	for _, id := range f.ids {
		out.TargetHealthDescriptions = append(out.TargetHealthDescriptions, elbtypes.TargetHealthDescription{Target: &elbtypes.TargetDescription{Id: aws.String(id)}, TargetHealth: &elbtypes.TargetHealth{State: elbtypes.TargetHealthStateEnumHealthy}})
	}
	return out, nil
}

type fakeCW struct {
	mu    sync.Mutex
	calls []*cloudwatch.PutMetricDataInput
}

func (f *fakeCW) PutMetricData(_ context.Context, in *cloudwatch.PutMetricDataInput, _ ...func(*cloudwatch.Options)) (*cloudwatch.PutMetricDataOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	return &cloudwatch.PutMetricDataOutput{}, nil
}

func TestFleetPublicationRequiresEveryHealthyObservation(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 10, 0, time.UTC)
	store := &fakeS3{objects: map[string]storedObject{}}
	cw := &fakeCW{}
	cfg := Config{ProjectID: "prj-test", ServiceID: "srv-test", InstanceID: "i-a", Bucket: "bucket", TargetGroupARN: "target-group"}
	a := AWS{Config: cfg, S3: store, ELB: fakeTargets{ids: []string{"i-b", "i-a"}}, CW: cw, Now: func() time.Time { return now }}
	if err := a.WriteObservation(context.Background(), 0, now.Truncate(time.Minute).Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	collector := servicescaling.FleetTelemetryCollector{Targets: a, Observations: a, Publisher: a, Now: a.Now, MaxAge: time.Minute}
	if err := collector.CollectAndPublish(context.Background()); err == nil || len(cw.calls) != 0 {
		t.Fatalf("missing target: error=%v publications=%d", err, len(cw.calls))
	}
	b := a
	b.Config.InstanceID = "i-b"
	if err := b.WriteObservation(context.Background(), 4, now.Truncate(time.Minute).Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := collector.CollectAndPublish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(cw.calls) != 1 || aws.ToFloat64(cw.calls[0].MetricData[0].Value) != 2 {
		t.Fatalf("unexpected metric: %#v", cw.calls)
	}
	metric := cw.calls[0]
	if aws.ToString(metric.Namespace) != Namespace || aws.ToString(metric.MetricData[0].MetricName) != MetricName || len(metric.MetricData[0].Dimensions) != 2 || aws.ToString(metric.MetricData[0].Dimensions[0].Value) != cfg.ProjectID || aws.ToString(metric.MetricData[0].Dimensions[1].Value) != cfg.ServiceID {
		t.Fatalf("metric identity or dimensions are incorrect: %#v", metric)
	}
	if err := collector.CollectAndPublish(context.Background()); err != nil || len(cw.calls) != 1 {
		t.Fatalf("duplicate window: error=%v publications=%d", err, len(cw.calls))
	}
	if _, err := b.HealthyTargets(context.Background()); err == nil {
		t.Fatal("non-leader accepted")
	}
}

func TestFleetPublicationEmitsRealIdleZero(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 10, 0, time.UTC)
	store := &fakeS3{objects: map[string]storedObject{}}
	cw := &fakeCW{}
	a := AWS{Config: Config{ProjectID: "prj-test", ServiceID: "srv-test", InstanceID: "i-a", Bucket: "bucket", TargetGroupARN: "target"}, S3: store, ELB: fakeTargets{ids: []string{"i-a"}}, CW: cw, Now: func() time.Time { return now }}
	if err := a.WriteObservation(context.Background(), 0, now.Truncate(time.Minute).Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	collector := servicescaling.FleetTelemetryCollector{Targets: a, Observations: a, Publisher: a, Now: a.Now, MaxAge: MaxSampleAge}
	if err := collector.CollectAndPublish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(cw.calls) != 1 || aws.ToFloat64(cw.calls[0].MetricData[0].Value) != 0 {
		t.Fatalf("expected idle zero: %#v", cw.calls)
	}
}

func TestObservationRequiresCurrentCompletedWindow(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 10, 0, time.UTC)
	store := &fakeS3{objects: map[string]storedObject{}}
	a := AWS{Config: Config{ProjectID: "prj-test", ServiceID: "srv-test", InstanceID: "i-a", Bucket: "bucket", TargetGroupARN: "target"}, S3: store, Now: func() time.Time { return now }}
	window := now.Truncate(time.Minute).Add(-time.Minute)
	if err := a.WriteObservation(context.Background(), 0.25, window); err != nil {
		t.Fatal(err)
	}
	obs, err := a.InFlight(context.Background(), "i-a")
	if err != nil || obs.Count != 0.25 {
		t.Fatalf("observation=%+v err=%v", obs, err)
	}
	now = now.Add(time.Minute)
	if _, err := a.InFlight(context.Background(), "i-a"); err == nil {
		t.Fatal("old averaging window accepted")
	}
	if err := a.WriteObservation(context.Background(), 0, window); err == nil {
		t.Fatal("old averaging window written")
	}
}

func TestInstantaneousObservationCannotSatisfyTimeWeightedCollector(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 10, 0, time.UTC)
	store := &fakeS3{objects: map[string]storedObject{Prefix("srv-test") + "instances/i-a.json": {data: []byte(`{"service_id":"srv-test","instance_id":"i-a","count":0}`)}}}
	a := AWS{Config: Config{ProjectID: "prj-test", ServiceID: "srv-test", InstanceID: "i-a", Bucket: "bucket", TargetGroupARN: "target"}, S3: store, Now: func() time.Time { return now }}
	if _, err := a.InFlight(context.Background(), "i-a"); err == nil {
		t.Fatal("instantaneous instantaneous observation must not satisfy the new protocol")
	}
}

func TestMinuteClaimAdvancesAndAllowsSingleConcurrentWinner(t *testing.T) {
	store := &fakeS3{objects: map[string]storedObject{}}
	a := AWS{Config: Config{ProjectID: "prj-test", ServiceID: "srv-test", InstanceID: "i-a", Bucket: "bucket", TargetGroupARN: "target"}, S3: store}
	if won, err := a.claimMinute(context.Background(), 120); err != nil || !won {
		t.Fatalf("initial claim = %v, %v", won, err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			won, err := a.claimMinute(context.Background(), 180)
			if err != nil {
				t.Errorf("claim: %v", err)
			}
			results <- won
		}()
	}
	wg.Wait()
	close(results)
	winners := 0
	for won := range results {
		if won {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("claim winners = %d, want 1", winners)
	}
}
