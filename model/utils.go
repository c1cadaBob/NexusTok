package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/c1cadaBob/NexusTok/common"

	"gorm.io/gorm"
)

// 批量队列只存统计增量。用户用量和次数始终一起取出和重试。
type usageRow struct {
	id      int
	channel bool
}
type usageDelta struct{ used, requests int }

var usageQueue = struct {
	sync.Mutex
	pending map[usageRow]usageDelta
}{pending: make(map[usageRow]usageDelta)}

func addUsage(row usageRow, delta usageDelta) {
	usageQueue.Lock()
	defer usageQueue.Unlock()
	old := usageQueue.pending[row]
	usageQueue.pending[row] = usageDelta{sumUsage(old.used, delta.used), sumUsage(old.requests, delta.requests)}
}

func sumUsage(old, value int) int {
	sum := old + value
	if value > 0 && sum < old {
		common.SysError("累计用量超过上界")
		return math.MaxInt
	}
	if value < 0 && sum > old {
		common.SysError("累计用量超过下界")
		return math.MinInt
	}
	return sum
}

// 单行事务区分执行失败和提交结果未知，后者必须人工对账，不能重放增量。
func writeUsageRow(ctx context.Context, apply func(*gorm.DB) error) error {
	committing := false
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := apply(tx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		committing = true
		return nil
	})
	if err != nil && committing {
		return fmt.Errorf("%w: %w", ErrSettlementCommitUnknown, err)
	}
	return err
}

func flushUsage(ctx context.Context) error {
	usageQueue.Lock()
	rows := usageQueue.pending
	usageQueue.pending = make(map[usageRow]usageDelta)
	usageQueue.Unlock()
	var first error
	for row, d := range rows {
		if d.used == 0 && d.requests == 0 {
			continue
		}
		if ctx.Err() != nil {
			addUsage(row, d)
			first = ctx.Err()
			continue
		}
		err := writeUsageRow(ctx, func(tx *gorm.DB) error {
			if row.channel {
				return updateChannelUsedQuota(tx, row.id, d.used)
			}
			return updateUserUsedQuotaAndRequestCount(tx, row.id, d.used, d.requests)
		})
		if err == nil {
			continue
		}
		if !errors.Is(err, ErrSettlementCommitUnknown) {
			addUsage(row, d)
		}
		if first == nil {
			first = err
		}
		common.SysError(fmt.Sprintf("统计写回失败，渠道=%t，编号=%d，用量=%d，次数=%d，错误=%v", row.channel, row.id, d.used, d.requests, err))
	}
	return first
}

// StartUsageWriters 的停止函数应在请求与后台任务停止生产用量后调用。
func StartUsageWriters() func(context.Context) error {
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Go(func() {
		for ctx.Err() == nil {
			if common.DataExportEnabled {
				if err := saveQuotaDataCache(ctx); err != nil {
					common.SysError("看板写回失败 " + err.Error())
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(max(common.DataExportInterval, 1)) * time.Minute):
			}
		}
	})
	if common.BatchUpdateEnabled {
		workers.Go(func() {
			ticker := time.NewTicker(time.Duration(max(common.BatchUpdateInterval, 1)) * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = flushUsage(ctx)
				}
			}
		})
	}
	return func(deadline context.Context) error {
		cancel()
		done := make(chan error, 1)
		go func() {
			workers.Wait()
			if deadline.Err() != nil {
				done <- deadline.Err()
				return
			}
			err := flushUsage(deadline)
			if err != nil && deadline.Err() == nil {
				if retry := flushUsage(deadline); retry != nil || errors.Is(err, ErrSettlementCommitUnknown) {
					err = errors.Join(err, retry)
				} else {
					err = nil
				}
			}
			done <- errors.Join(err, saveQuotaDataCache(deadline))
		}()
		select {
		case err := <-done:
			return err
		case <-deadline.Done():
			return deadline.Err()
		}
	}
}

func RecordExist(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return false, err
}

func shouldUpdateRedis(fromDB bool, err error) bool {
	return common.RedisEnabled && fromDB && err == nil
}
