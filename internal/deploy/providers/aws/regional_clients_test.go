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

package aws

import (
	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"testing"
)

func TestImageClientsUseRequestedRegion(t *testing.T) {
	p := &Provider{config: awssdk.Config{Region: "us-east-1"}}
	clients, err := p.ImageClients("us-west-2")
	if err != nil {
		t.Fatal(err)
	}
	ec2Client, ok := clients.EC2.(*ec2.Client)
	if !ok {
		t.Fatalf("EC2 client=%T", clients.EC2)
	}
	s3Client, ok := clients.S3.(*s3.Client)
	if !ok {
		t.Fatalf("S3 client=%T", clients.S3)
	}
	if ec2Client.Options().Region != "us-west-2" || s3Client.Options().Region != "us-west-2" {
		t.Fatalf("regions EC2=%q S3=%q", ec2Client.Options().Region, s3Client.Options().Region)
	}
	if _, err := p.ImageClients(""); err == nil {
		t.Fatal("missing image region accepted")
	}
}
