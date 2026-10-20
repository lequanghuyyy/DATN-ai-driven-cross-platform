package orderload

import (
	"context"
	"sync"
	"time"
)

type Response struct {
	HTTPStatus       int
	ProcessingStatus string
	EventRecordID    string
	OrderID          string
	ErrorCode        string
}

type Sender func(context.Context, Event) Response

type RunResult struct {
	Results     []ResultRecord
	Sent        int
	Processed   int
	Quarantined int
	Failed      int
	Cancelled   int
}

func Execute(ctx context.Context, startAt time.Time, concurrency int, events []Event, send Sender, observe func(ResultRecord)) RunResult {
	if concurrency < 1 {
		concurrency = 1
	}
	result := RunResult{Results: make([]ResultRecord, 0, len(events))}
	results := make(chan ResultRecord, len(events))
	semaphore := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, event := range events {
		wait := time.Until(startAt.Add(time.Duration(event.ScheduledOffsetMS) * time.Millisecond))
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				result.Cancelled += len(events) - event.Sequence
				goto finish
			case <-timer.C:
			}
		}
		select {
		case semaphore <- struct{}{}:
		case <-ctx.Done():
			result.Cancelled += len(events) - event.Sequence
			goto finish
		}
		wg.Add(1)
		go func(current Event) {
			defer wg.Done()
			defer func() { <-semaphore }()
			sent := time.Now().UTC()
			response := send(ctx, current)
			received := time.Now().UTC()
			status := response.ProcessingStatus
			if status == "" {
				status = "failed"
			}
			record := ResultRecord{Sequence: current.Sequence, SentAt: sent.Format(time.RFC3339Nano), ReceivedAt: received.Format(time.RFC3339Nano), HTTPStatus: response.HTTPStatus, ProcessingStatus: status, LatencyMS: received.Sub(sent).Milliseconds(), EventRecordID: response.EventRecordID, OrderID: response.OrderID, ErrorCode: response.ErrorCode}
			results <- record
		}(event)
	}

finish:
	wg.Wait()
	close(results)
	for record := range results {
		result.Results = append(result.Results, record)
		result.Sent++
		switch record.ProcessingStatus {
		case "processed":
			result.Processed++
		case "quarantined":
			result.Quarantined++
		case "cancelled":
			result.Cancelled++
		default:
			result.Failed++
		}
		if observe != nil {
			observe(record)
		}
	}
	return result
}
