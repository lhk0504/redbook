// Package snowflake 基于 twitter/snowflake 算法的分布式唯一 ID 生成器。
//
// 使用方式：
//   - 应用启动时调用 snowflake.Init("2024-01-01", workerID) 初始化
//   - 业务代码中调用 snowflake.GenID() 获取唯一 int64 ID
//   - workerID 通过配置文件指定，多实例需分配不同值以避免 ID 冲突
package snowflake

import (
	"fmt"
	"sync"
	"time"

	"github.com/bwmarrin/snowflake"
)

// node 是 Snowflake 算法的节点实例，Init 成功后赋值。
// 使用 sync.Once 保证只初始化一次，线程安全。
var (
	node *snowflake.Node
	once sync.Once
)

// Init 初始化 Snowflake 节点。
//
//	startTime: 起始时间，格式 "2006-01-02"。算法会以该时间的毫秒值作为 epoch 起点，
//	           合理设置可以延长 ID 可用年限（从该时间起约 69 年）。
//	workerID:  工作节点 ID，范围 0~1023。多实例部署时每个实例需要不同值。
//
// 多次调用 Init 是安全的，只有第一次生效。
func Init(startTime string, workerID int64) error {
	var initErr error
	once.Do(func() {
		// 解析起始时间并设置为 epoch
		st, err := time.Parse("2006-01-02", startTime)
		if err != nil {
			initErr = fmt.Errorf("parse start time: %w", err)
			return
		}
		snowflake.Epoch = st.UnixMilli()

		// 创建节点
		node, initErr = snowflake.NewNode(workerID)
		if initErr != nil {
			initErr = fmt.Errorf("new snowflake node: %w", initErr)
		}
	})
	return initErr
}

// GenID 生成一个全局唯一的 int64 ID。
//
// 返回值：
//   - 保证在整个分布式系统中唯一（前提：各实例 workerID 不同）
//   - 趋势递增（非严格连续，允许少量乱序）
//   - 适合作为 MySQL 主键（B+ 树插入效率高）
//
// 调用前必须先调用 Init，否则 panic。
func GenID() int64 {
	if node == nil {
		panic("snowflake not initialized, call Init first")
	}
	return node.Generate().Int64()
}
