-- 点赞 Lua 脚本：原子性写入两个 ZSet + 更新笔记计数 + 更新作者获赞数
-- KEYS[1] = user:liked:{user_id}     用户点赞列表（全量）
-- KEYS[2] = note:liked:{note_id}     笔记点赞用户列表（最近 max_len 条）
-- KEYS[3] = note:{note_id}           笔记详情 Hash（含 like_count 字段）
-- KEYS[4] = user:count:{author_id}   作者计数 Hash（含 liked_count 字段）
-- ARGV[1] = note_id
-- ARGV[2] = user_id
-- ARGV[3] = timestamp
-- ARGV[4] = max_len（笔记点赞用户列表最大长度）
-- 返回：like_count（笔记最新点赞数）

local user_like_zset = KEYS[1]
local note_like_zset = KEYS[2]
local note_hash = KEYS[3]
local author_count_hash = KEYS[4]
local note_id = ARGV[1]
local user_id = ARGV[2]
local ts = ARGV[3]
local max_len = tonumber(ARGV[4])

-- 已赞则直接返回当前 like_count（幂等）
if redis.call('ZSCORE', user_like_zset, note_id) then
    return tonumber(redis.call('HGET', note_hash, 'like_count')) or 0
end

-- 写入用户点赞列表（全量保留）
redis.call('ZADD', user_like_zset, ts, note_id)

-- 写入笔记点赞用户列表，并裁剪至最近 max_len 条
redis.call('ZADD', note_like_zset, ts, user_id)
redis.call('ZREMRANGEBYRANK', note_like_zset, 0, -(max_len + 1))

-- 笔记 like_count +1
local count = redis.call('HINCRBY', note_hash, 'like_count', 1)

-- 作者获赞数 +1
redis.call('HINCRBY', author_count_hash, 'liked_count', 1)

return count
