-- KEYS[1]   : 当前分钟桶的 key （例如 "minute:202305311430"）
-- KEYS[2]   : 目标热榜 key     （例如 "hot:current"）
-- KEYS[3..62]: 最近60个分钟桶的 key 列表（需包含当前桶，顺序任意）

local current_bucket = KEYS[1]
local hot_key        = KEYS[2]

-- 1. 检查当前分钟桶是否为空（不存在或 ZCARD == 0）
local count = redis.call('ZCARD', current_bucket)
if count == 0 then
    -- 插入虚拟成员（分数0），使桶不再为空
    redis.call('ZADD', current_bucket, 0, '__init__')
    -- 设置桶的过期时间（保留2小时，避免内存堆积）
    redis.call('EXPIRE', current_bucket, 7200)

    -- 2. 合并过去60个桶到热榜
    --    ZUNIONSTORE destination numkeys key [key ...]
    local num_keys = #KEYS - 2   -- 减去前两个固定 key
    redis.call('ZUNIONSTORE', hot_key, num_keys, unpack(KEYS, 3))
    redis.call('ZREMRANGEBYRANK', hot_key, 0, -11)   -- 保留最后10个（最高分）
    -- 3. 设置热榜过期时间（比窗口稍长，例如120秒）
    redis.call('EXPIRE', hot_key, 120)
end
return redis.call('ZRANGE', hot_key, 0, -1)
