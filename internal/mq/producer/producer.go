// Package producer 消息生产者，封装 RocketMQ 同步发送。
//
// 使用方式：
//
//	p := producer.NewRocketMQProducer("127.0.0.1:9876", "redbook-producer")
//	defer p.Shutdown()
//	err := p.Send("note_publish", "note:123", `{"note_id":123}`)
package producer

import (
	"context"
	"fmt"
	"log"

	"github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/primitive"
	"github.com/apache/rocketmq-client-go/v2/producer"
)

// Producer 消息生产者接口。
// 当前有 RocketMQProducer 和 LogProducer 两个实现。
type Producer interface {
	Send(ctx context.Context, topic string, key string, payload string) error
}

// RocketMQProducer 基于 RocketMQ 的生产者实现。
type RocketMQProducer struct {
	client rocketmq.Producer
}

// NewRocketMQProducer 创建并启动 RocketMQ 生产者。
//
//	nameServer: RocketMQ Name Server 地址，如 "127.0.0.1:9876"
//	groupName:  生产者组名
func NewRocketMQProducer(nameServer string, groupName string) (*RocketMQProducer, error) {
	p, err := rocketmq.NewProducer(
		producer.WithNameServer([]string{nameServer}),
		producer.WithGroupName(groupName),
		producer.WithRetry(3),
	)
	if err != nil {
		return nil, fmt.Errorf("new rocketmq producer: %w", err)
	}
	if err := p.Start(); err != nil {
		return nil, fmt.Errorf("start rocketmq producer: %w", err)
	}
	return &RocketMQProducer{client: p}, nil
}

// Send 同步发送一条消息到 RocketMQ。
//
//	topic:   目标 topic，如 "note_publish"
//	key:     消息 key，用于分区有序 + consumer 幂等去重
//	payload: 消息体 JSON 字符串
func (p *RocketMQProducer) Send(ctx context.Context, topic string, key string, payload string) error {
	msg := &primitive.Message{
		Topic: topic,
		Body:  []byte(payload),
	}
	msg.WithKeys([]string{key})

	_, err := p.client.SendSync(ctx, msg)
	if err != nil {
		return fmt.Errorf("send message to topic=%s key=%s: %w", topic, key, err)
	}
	return nil
}

// Shutdown 优雅关闭生产者。
func (p *RocketMQProducer) Shutdown() error {
	return p.client.Shutdown()
}

// LogProducer 仅打印日志的生产者，用于开发阶段（RocketMQ 未部署时）。
type LogProducer struct{}

func (p *LogProducer) Send(_ context.Context, topic string, key string, payload string) error {
	log.Printf("[MQ-SEND] topic=%s key=%s payload=%s", topic, key, payload)
	return nil
}
