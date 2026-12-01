// SPDX-FileCopyrightText: Copyright (C) SchedMD LLC.
// SPDX-License-Identifier: Apache-2.0

package collector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/SlinkyProject/slurm-client/api/v0041"
	"github.com/SlinkyProject/slurm-client/pkg/client"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
)

const emptyStatsBody = `{"statistics": {}}`

// largeCountersBody carries a schedule_cycle_sum seen on a busy controller,
// past 2^31, and an unused RPC count past 2^31.
const largeCountersBody = `{"statistics": {
	"schedule_cycle_sum": 2148644006,
	"schedule_cycle_total": 6398,
	"job_states_ts": {"set": true, "infinite": false, "number": 1796140000},
	"rpcs_by_message_type": [{"message_type": "REQUEST_PARTITION_INFO", "count": 3000000000}]
}}`

// badFieldBody has a field that cannot decode ahead of job_states_ts.
const badFieldBody = `{"statistics": {
	"schedule_cycle_sum": "not a number",
	"schedule_cycle_total": 6398,
	"job_states_ts": {"set": true, "infinite": false, "number": 1796140000}
}}`

const slurmctldDownBody = `{"errors": [{"error": "Unable to contact slurm controller (connect failure)"}], "statistics": {}}`

// newSlurmClient returns a slurm client pointed at a test server running handler.
func newSlurmClient(t *testing.T, handler http.HandlerFunc) client.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	slurmClient, err := client.NewClient(&client.Config{Server: server.URL, AuthToken: "token"})
	if err != nil {
		t.Fatal(err)
	}
	return slurmClient
}

// newDiagClient returns a slurm client whose server answers the diag endpoint
// like slurmrestd, with status and body.
func newDiagClient(t *testing.T, status int, body string) client.Client {
	t.Helper()
	return newSlurmClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slurm/v0.0.41/diag/" || r.Header.Get("X-SLURM-USER-TOKEN") != "token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

// statsBody is the diag response carrying the shared stats fixture.
func statsBody(t *testing.T) string {
	t.Helper()
	body, err := json.Marshal(api.V0041OpenapiDiagResp{Statistics: stats.V0041StatsMsg})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// collectCount returns how many metrics one Collect emits.
func collectCount(c prometheus.Collector) int {
	ch := make(chan prometheus.Metric)
	go func() {
		c.Collect(ch)
		close(ch)
	}()
	var got int
	for range ch {
		got++
	}
	return got
}

func TestSchedulerCollector_getSchedulerMetrics(t *testing.T) {
	type fields struct {
		status int
		body   string
	}
	type args struct {
		ctx context.Context
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		want    *SchedulerMetrics
		wantErr bool
	}{
		{
			name: "empty",
			fields: fields{
				status: http.StatusOK,
				body:   emptyStatsBody,
			},
			args: args{
				ctx: context.TODO(),
			},
			want: &SchedulerMetrics{},
		},
		{
			name: "test data",
			fields: fields{
				status: http.StatusOK,
				body:   statsBody(t),
			},
			args: args{
				ctx: context.TODO(),
			},
			want: &SchedulerMetrics{
				ScheduleCycleDepth:     1,
				ScheduleCycleLast:      1,
				ScheduleCycleMax:       1,
				ScheduleCycleMean:      1,
				ScheduleCycleMeanDepth: 1,
				ScheduleCyclePerMinute: 1,
				ScheduleCycleSum:       1,
				ScheduleCycleTotal:     1,
				ScheduleQueueLength:    1,
				ScheduleExit: ScheduleExitFields{
					DefaultQueueDepth: 2,
					EndJobQueue:       2,
					Licenses:          2,
					MaxJobStart:       2,
					MaxRpcCnt:         2,
					MaxSchedTime:      2,
				},

				BfActive:             true,
				BfBackfilledHetJobs:  3,
				BfBackfilledJobs:     3,
				BfCycleCounter:       3,
				BfCycleLast:          3,
				BfCycleMax:           3,
				BfCycleMean:          3,
				BfCycleSum:           3,
				BfDepthMean:          3,
				BfDepthMeanTry:       3,
				BfDepthSum:           3,
				BfDepthTrySum:        3,
				BfLastBackfilledJobs: 3,
				BfLastDepth:          3,
				BfLastDepthTry:       3,
				BfQueueLen:           3,
				BfQueueLenMean:       3,
				BfQueueLenSum:        3,
				BfTableSize:          3,
				BfTableSizeMean:      3,
				BfTableSizeSum:       3,
				BfWhenLastCycle:      3,
				BfExit: BfExitFields{
					BfMaxJobStart:   4,
					BfMaxJobTest:    4,
					BfMaxTime:       4,
					BfNodeSpaceSize: 4,
					EndJobQueue:     4,
					StateChanged:    4,
				},

				JobStatesTs:   5,
				JobsCanceled:  5,
				JobsCompleted: 5,
				JobsFailed:    5,
				JobsPending:   5,
				JobsRunning:   5,
				JobsStarted:   5,
				JobsSubmitted: 5,

				AgentCount:       6,
				AgentQueueSize:   6,
				AgentThreadCount: 6,

				ServerThreadCount: 7,

				DbdAgentQueueSize: 8,
			},
		},
		{
			name: "counters past int32",
			fields: fields{
				status: http.StatusOK,
				body:   largeCountersBody,
			},
			args: args{
				ctx: context.TODO(),
			},
			want: &SchedulerMetrics{
				ScheduleCycleSum:   2148644006,
				ScheduleCycleTotal: 6398,
				JobStatesTs:        1796140000,
			},
		},
		{
			name: "field that cannot decode",
			fields: fields{
				status: http.StatusOK,
				body:   badFieldBody,
			},
			args: args{
				ctx: context.TODO(),
			},
			want: &SchedulerMetrics{
				ScheduleCycleTotal: 6398,
				JobStatesTs:        1796140000,
				DecodeError:        true,
			},
		},
		{
			name: "slurmctld down",
			fields: fields{
				status: http.StatusInternalServerError,
				body:   slurmctldDownBody,
			},
			args: args{
				ctx: context.TODO(),
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "invalid json",
			fields: fields{
				status: http.StatusOK,
				body:   `{"statistics": `,
			},
			args: args{
				ctx: context.TODO(),
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newSchedulerCollector(newDiagClient(t, tt.fields.status, tt.fields.body))
			got, err := c.getSchedulerMetrics(tt.args.ctx)
			if (err != nil) != tt.wantErr {
				t.Errorf("schedulerCollector.getSchedulerMetrics() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			opts := []cmp.Option{
				cmpopts.IgnoreUnexported(SchedulerMetrics{}),
			}
			if diff := cmp.Diff(tt.want, got, opts...); diff != "" {
				t.Errorf("schedulerCollector.getSchedulerMetrics() = (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestSchedulerCollector_Collect(t *testing.T) {
	type fields struct {
		status int
		body   string
	}
	tests := []struct {
		name     string
		fields   fields
		wantNone bool
	}{
		{
			name: "empty",
			fields: fields{
				status: http.StatusOK,
				body:   emptyStatsBody,
			},
		},
		{
			name: "data",
			fields: fields{
				status: http.StatusOK,
				body:   statsBody(t),
			},
		},
		{
			name: "failure",
			fields: fields{
				status: http.StatusInternalServerError,
				body:   slurmctldDownBody,
			},
			wantNone: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newSchedulerCollector(newDiagClient(t, tt.fields.status, tt.fields.body))
			c.refresh()
			got := collectCount(c)
			if !tt.wantNone {
				assert.Greater(t, got, 0)
			} else {
				assert.Equal(t, 0, got)
			}
		})
	}
}

func TestSchedulerCollector_Collect_usesLastPoll(t *testing.T) {
	var calls atomic.Int32
	c := newSchedulerCollector(newSlurmClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, emptyStatsBody)
	}))
	assert.Equal(t, 0, collectCount(c))

	c.refresh()
	for range 3 {
		assert.Greater(t, collectCount(c), 0)
	}
	assert.EqualValues(t, 1, calls.Load())
}

func TestNewSchedulerCollector_polls(t *testing.T) {
	c := NewSchedulerCollector(newDiagClient(t, http.StatusOK, statsBody(t)), time.Hour)
	assert.Eventually(t, func() bool { return collectCount(c) > 0 }, time.Second, 10*time.Millisecond)
}

func TestSchedulerCollector_getSchedulerMetrics_serverPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/slurmrestd/slurm/v0.0.41/diag/", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, emptyStatsBody)
	}))
	t.Cleanup(server.Close)
	slurmClient, err := client.NewClient(&client.Config{Server: server.URL + "/slurmrestd", AuthToken: "token"})
	assert.NoError(t, err)

	_, err = newSchedulerCollector(slurmClient).getSchedulerMetrics(context.TODO())
	assert.NoError(t, err)
}

func TestSchedulerCollector_Describe(t *testing.T) {
	type fields struct {
		slurmClient client.Client
	}
	type args struct {
		ch chan *prometheus.Desc
	}
	tests := []struct {
		name   string
		fields fields
		args   args
	}{
		{
			name: "test",
			fields: fields{
				slurmClient: newDiagClient(t, http.StatusOK, statsBody(t)),
			},
			args: args{
				ch: make(chan *prometheus.Desc),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newSchedulerCollector(tt.fields.slurmClient)
			c.refresh()
			go func() {
				c.Describe(tt.args.ch)
				close(tt.args.ch)
			}()
			var desc *prometheus.Desc
			for desc = range tt.args.ch {
				assert.NotNil(t, desc)
			}
		})
	}
}
