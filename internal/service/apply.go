package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"example.com/oci-tenancy-tag-manager/internal/tags"
)

var ErrConflict = errors.New("optimistic concurrency conflict")

type InstanceAPI interface {
	GetInstance(ctx context.Context, region, ocid string) (model.InstanceState, error)
	UpdateInstance(
		ctx context.Context,
		state model.InstanceState,
		defined map[string]map[string]interface{},
		freeform map[string]string,
	) error
}

type ApplyOptions struct {
	Execute         bool
	Parallelism     int
	MaxInstances    int
	ConflictRetries int
}

type applyTask struct {
	index int
	group model.Group
	ref   model.InstanceRef
}

func ApplyGroups(
	ctx context.Context,
	api InstanceAPI,
	groups []model.Group,
	options ApplyOptions,
) (model.ChangeReport, error) {
	tasks := make([]applyTask, 0)
	for _, group := range groups {
		for _, ref := range group.Instances {
			tasks = append(tasks, applyTask{
				index: len(tasks),
				group: group,
				ref:   ref,
			})
		}
	}
	if len(tasks) > options.MaxInstances {
		return model.ChangeReport{}, fmt.Errorf(
			"refusing to process %d instances; safety.max_instances is %d",
			len(tasks),
			options.MaxInstances,
		)
	}
	if options.Parallelism < 1 {
		options.Parallelism = 1
	}
	if options.ConflictRetries < 1 {
		options.ConflictRetries = 1
	}

	report := model.ChangeReport{
		GeneratedAt: time.Now().UTC(),
		Execute:     options.Execute,
		Changes:     make([]model.Change, len(tasks)),
	}
	taskChannel := make(chan applyTask)
	var workers sync.WaitGroup
	var failureCount atomic.Int64
	for i := 0; i < options.Parallelism; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for task := range taskChannel {
				change := applyOne(ctx, api, task.group, task.ref, options)
				if change.Error != "" {
					failureCount.Add(1)
				}
				report.Changes[task.index] = change
			}
		}()
	}
	for _, task := range tasks {
		taskChannel <- task
	}
	close(taskChannel)
	workers.Wait()

	if failures := failureCount.Load(); failures > 0 {
		return report, fmt.Errorf("%d instance operation(s) failed", failures)
	}
	return report, nil
}

func applyOne(
	ctx context.Context,
	api InstanceAPI,
	group model.Group,
	ref model.InstanceRef,
	options ApplyOptions,
) model.Change {
	change := model.Change{Group: group.Name, OCID: ref.OCID, Region: ref.Region}
	for attempt := 0; attempt < options.ConflictRetries; attempt++ {
		state, err := api.GetInstance(ctx, ref.Region, ref.OCID)
		if err != nil {
			change.Status = "failed"
			change.Error = fmt.Sprintf("get instance: %v", err)
			return change
		}
		change.DisplayName = state.DisplayName
		change.BeforeDefined = state.DefinedTags
		change.BeforeFreeform = state.FreeformTags

		if ref.ExpectedDisplayName != "" && state.DisplayName != ref.ExpectedDisplayName {
			change.Status = "failed"
			change.Error = fmt.Sprintf(
				"display name mismatch: expected %q, found %q",
				ref.ExpectedDisplayName,
				state.DisplayName,
			)
			return change
		}
		if strings.EqualFold(state.LifecycleState, "TERMINATED") ||
			strings.EqualFold(state.LifecycleState, "TERMINATING") {
			change.Status = "failed"
			change.Error = "instance is terminating or terminated"
			return change
		}

		defined, freeform, changed := tags.Reconcile(
			state.DefinedTags,
			state.FreeformTags,
			group.Set,
			group.Remove,
		)
		change.AfterDefined = defined
		change.AfterFreeform = freeform
		if !changed {
			change.Status = "unchanged"
			return change
		}
		if !options.Execute {
			change.Status = "planned"
			return change
		}
		if err := api.UpdateInstance(ctx, state, defined, freeform); err != nil {
			if errors.Is(err, ErrConflict) && attempt+1 < options.ConflictRetries {
				continue
			}
			change.Status = "failed"
			change.Error = fmt.Sprintf("update instance: %v", err)
			return change
		}
		change.Status = "updated"
		return change
	}
	change.Status = "failed"
	change.Error = "optimistic concurrency retries exhausted"
	return change
}
