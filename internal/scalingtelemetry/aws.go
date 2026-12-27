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

// Package scalingtelemetry implements the AWS data-plane adapters for the
// service concurrency metric. It does not configure a scaling policy.
package scalingtelemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/servicescaling"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	Namespace  = "LVXDeploy/Service"
	MetricName = "ChatRequestsInFlightPerHealthyTargetMean"
)

var safeID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

type S3API interface {
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

type TargetAPI interface {
	DescribeTargetHealth(context.Context, *elasticloadbalancingv2.DescribeTargetHealthInput, ...func(*elasticloadbalancingv2.Options)) (*elasticloadbalancingv2.DescribeTargetHealthOutput, error)
}

type CloudWatchAPI interface {
	PutMetricData(context.Context, *cloudwatch.PutMetricDataInput, ...func(*cloudwatch.Options)) (*cloudwatch.PutMetricDataOutput, error)
}

// Config identifies exactly one project service and one instance.
type Config struct {
	ProjectID      string
	ServiceID      string
	InstanceID     string
	Bucket         string
	TargetGroupARN string
}

func (c Config) Validate() error {
	if !safeID.MatchString(c.ProjectID) || !safeID.MatchString(c.ServiceID) || !safeID.MatchString(c.InstanceID) || c.Bucket == "" || c.TargetGroupARN == "" {
		return fmt.Errorf("incomplete or invalid scaling telemetry configuration")
	}
	return nil
}

func Prefix(serviceID string) string { return ".lvx-deploy/scaling/" + serviceID + "/" }

// Version the storage protocol and metric separately from the earlier
// instantaneous gauge so mixed fleets cannot combine incompatible values.
func telemetryPrefix(serviceID string) string { return Prefix(serviceID) + "v2/" }

// ValidServiceID prevents a teardown from widening a service-scoped prefix.
func ValidServiceID(serviceID string) bool {
	return strings.HasPrefix(serviceID, "srv-") && safeID.MatchString(serviceID) && len(serviceID) > len("srv-")
}

type observation struct {
	ServiceID   string    `json:"service_id"`
	InstanceID  string    `json:"instance_id"`
	Count       float64   `json:"count"`
	ObservedAt  time.Time `json:"observed_at"`
	WindowStart time.Time `json:"window_start"`
}

// AWS supplies target discovery, observation storage, and publication to the
// generic fail-closed collector. All clients must use the service region.
type AWS struct {
	Config Config
	S3     S3API
	ELB    TargetAPI
	CW     CloudWatchAPI
	Now    func() time.Time
}

// WriteObservation stores a completed-minute mean. An absent or failed write
// remains missing data; it is never replaced with a zero observation.
func (a AWS) WriteObservation(ctx context.Context, count float64, windowStart time.Time) error {
	if err := a.Config.Validate(); err != nil || a.S3 == nil || a.Now == nil || count < 0 || math.IsNaN(count) || math.IsInf(count, 0) || !windowStart.UTC().Equal(a.Now().UTC().Truncate(time.Minute).Add(-time.Minute)) {
		return fmt.Errorf("invalid scaling observation configuration or count")
	}
	body, err := json.Marshal(observation{ServiceID: a.Config.ServiceID, InstanceID: a.Config.InstanceID, Count: count, ObservedAt: a.Now().UTC(), WindowStart: windowStart.UTC()})
	if err != nil {
		return err
	}
	_, err = a.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(a.Config.Bucket), Key: aws.String(telemetryPrefix(a.Config.ServiceID) + "instances/" + a.Config.InstanceID + ".json"), Body: bytes.NewReader(body), ContentType: aws.String("application/json")})
	return err
}

// HealthyTargets returns only healthy instance targets and elects the
// lexicographically first healthy instance to collect. Each discovery and
// recheck repeats election, so changed membership suppresses publication.
func (a AWS) HealthyTargets(ctx context.Context) (servicescaling.HealthyTargets, error) {
	if err := a.Config.Validate(); err != nil || a.ELB == nil || a.Now == nil {
		return servicescaling.HealthyTargets{}, fmt.Errorf("invalid target discovery configuration")
	}
	out, err := a.ELB.DescribeTargetHealth(ctx, &elasticloadbalancingv2.DescribeTargetHealthInput{TargetGroupArn: aws.String(a.Config.TargetGroupARN)})
	if err != nil {
		return servicescaling.HealthyTargets{}, err
	}
	var ids []string
	for _, target := range out.TargetHealthDescriptions {
		if target.TargetHealth == nil || target.TargetHealth.State != elbtypes.TargetHealthStateEnumHealthy {
			continue
		}
		if target.Target == nil || !safeID.MatchString(aws.ToString(target.Target.Id)) {
			return servicescaling.HealthyTargets{}, fmt.Errorf("healthy target is missing an instance ID")
		}
		ids = append(ids, aws.ToString(target.Target.Id))
	}
	sort.Strings(ids)
	if len(ids) == 0 || ids[0] != a.Config.InstanceID {
		return servicescaling.HealthyTargets{}, ErrNotCollector
	}
	return servicescaling.HealthyTargets{InstanceIDs: ids, ObservedAt: a.Now().UTC()}, nil
}

// InFlight reads one identified target's observation; the generic collector
// validates its timestamp and value before publishing.
func (a AWS) InFlight(ctx context.Context, id string) (servicescaling.InFlightObservation, error) {
	if err := a.Config.Validate(); err != nil || a.S3 == nil || !safeID.MatchString(id) {
		return servicescaling.InFlightObservation{}, fmt.Errorf("invalid observation request")
	}
	out, err := a.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(a.Config.Bucket), Key: aws.String(telemetryPrefix(a.Config.ServiceID) + "instances/" + id + ".json")})
	if err != nil {
		return servicescaling.InFlightObservation{}, err
	}
	if out == nil || out.Body == nil {
		return servicescaling.InFlightObservation{}, fmt.Errorf("observation body is unavailable")
	}
	defer out.Body.Close()
	body, err := io.ReadAll(io.LimitReader(out.Body, 4097))
	if err != nil || len(body) > 4096 {
		return servicescaling.InFlightObservation{}, fmt.Errorf("invalid observation body")
	}
	var record observation
	if err := json.Unmarshal(body, &record); err != nil || record.ServiceID != a.Config.ServiceID || record.InstanceID != id || a.Now == nil || !record.WindowStart.Equal(a.Now().UTC().Truncate(time.Minute).Add(-time.Minute)) {
		return servicescaling.InFlightObservation{}, fmt.Errorf("invalid observation identity or JSON")
	}
	return servicescaling.InFlightObservation{Count: record.Count, ObservedAt: record.ObservedAt}, nil
}

// PublishInFlight first claims a minute using S3 conditional writes. A failed
// publish is not retried in the same minute: a gap is safer than publishing a
// second, potentially inconsistent aggregate after an ambiguous AWS failure.
func (a AWS) PublishInFlight(ctx context.Context, now time.Time, value float64) error {
	if err := a.Config.Validate(); err != nil || a.S3 == nil || a.CW == nil || now.IsZero() || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return fmt.Errorf("invalid scaling metric publication")
	}
	claimed, err := a.claimMinute(ctx, now.UTC().Truncate(time.Minute).Unix())
	if err != nil || !claimed {
		return err
	}
	_, err = a.CW.PutMetricData(ctx, &cloudwatch.PutMetricDataInput{
		Namespace:  aws.String(Namespace),
		MetricData: []cwtypes.MetricDatum{{MetricName: aws.String(MetricName), Timestamp: aws.Time(now.UTC()), Unit: cwtypes.StandardUnitCount, Value: aws.Float64(value), StorageResolution: aws.Int32(60), Dimensions: []cwtypes.Dimension{{Name: aws.String("ProjectId"), Value: aws.String(a.Config.ProjectID)}, {Name: aws.String("ServiceId"), Value: aws.String(a.Config.ServiceID)}}}},
	})
	return err
}

func (a AWS) claimMinute(ctx context.Context, minute int64) (bool, error) {
	key := telemetryPrefix(a.Config.ServiceID) + "last-publication.json"
	body, _ := json.Marshal(struct {
		Minute int64 `json:"minute"`
	}{minute})
	put := func(match, none *string) error {
		_, err := a.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(a.Config.Bucket), Key: aws.String(key), Body: bytes.NewReader(body), IfMatch: match, IfNoneMatch: none, ContentType: aws.String("application/json")})
		return err
	}
	err := put(nil, aws.String("*"))
	if err == nil {
		return true, nil
	}
	if !awsapierr.HasCode(err, "PreconditionFailed") && !awsapierr.HasCode(err, "ConditionalRequestConflict") {
		return false, err
	}
	out, err := a.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(a.Config.Bucket), Key: aws.String(key)})
	if err != nil {
		return false, err
	}
	if out == nil || out.Body == nil {
		return false, fmt.Errorf("scaling metric claim body is unavailable")
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, 1025))
	if err != nil || len(data) > 1024 || out.ETag == nil {
		return false, fmt.Errorf("invalid scaling metric claim")
	}
	var previous struct {
		Minute int64 `json:"minute"`
	}
	if json.Unmarshal(data, &previous) != nil || previous.Minute <= 0 {
		return false, fmt.Errorf("invalid scaling metric claim")
	}
	if previous.Minute >= minute {
		return false, nil
	}
	err = put(out.ETag, nil)
	if awsapierr.HasCode(err, "PreconditionFailed") || awsapierr.HasCode(err, "ConditionalRequestConflict") {
		return false, nil
	}
	return err == nil, err
}
