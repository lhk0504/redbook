

-- keys: KEYS[1] 限流的唯一标识符 (例如: "rate_limit:user:123")
-- args: ARGV[1] rate (每秒生成的令牌数)
-- args: ARGV[2] capacity (桶的最大容量)
-- args: ARGV[3] now (当前的 Unix 时间戳，精确到秒/浮点数)
-- args: ARGV[4] requested (本次请求需要的令牌数)

local key = KEYS[1]
local rate = tonumber(ARGV[1])
local capacity = tonumber(ARGV[2])
local now = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])


-- 获取当前桶的剩余令牌数和最后一次更新时间
local bucket = redis.call('HMGET', key, 'tokens', 'last_update')
local tokens = tonumber(bucket[1])
local last_update = tonumber(bucket[2])

-- 第一次访问，初始化桶已满
if tokens == nil then
    tokens = capacity
    last_update = now
end
-- 1. 计算时间差，动态补充令牌
local elapsed = math.max(0, now - last_update)
local new_tokens = elapsed * rate
tokens = math.min(capacity, tokens + new_tokens)
local allowed = 0

-- 2. 判断剩余令牌是否足够
if tokens >= requested then
    tokens = tokens - requested
    allowed = 1
end

-- 3. 将最新的令牌数和时间更新回 Redis
redis.call('HMSET', key, 'tokens', tokens, 'last_update', now)
-- 4. 优化：设置 key 的过期时间，防止冷数据长期占用 Redis 内存
-- 过期时间设置为“重新填满空桶所需的时间” + 5秒缓冲
local fill_time = math.ceil(capacity / rate)
redis.call('EXPIRE', key, fill_time + 5)

return allowed