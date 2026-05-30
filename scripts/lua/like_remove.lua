-- 取消点赞 Lua 脚本：原子性从两个 ZSet 中移除 + 更新笔记计数 + 更新作者获赞数
-- KEYS[1] = user:liked:{user_id}     用户点赞列表
-- KEYS[2] = note:liked:{note_id}     笔记点赞用户列表
-- KEYS[3] = note:{note_id}           笔记详情 Hash（含 like_count 字段）
-- KEYS[4] = user:count:{author_id}   作者计数 Hash（含 liked_count 字段）
-- ARGV[1] = note_id
-- ARGV[2] = user_id
-- 返回：like_count（笔记最新点赞数）

local user_like_zset = KEYS[1]
local note_like_zset = KEYS[2]
local note_hash = KEYS[3]
local author_count_hash = KEYS[4]
local note_id = ARGV[1]
local user_id = ARGV[2]

-- 未赞过则直接返回当前 like_count（幂等）
if not redis.call('ZSCORE', user_like_zset, note_id) then
    return tonumber(redis.call('HGET', note_hash, 'like_count')) or 0
end

-- 从两个 ZSet 中移除
redis.call('ZREM', user_like_zset, note_id)
redis.call('ZREM', note_like_zset, user_id)

-- 笔记 like_count -1（不低于 0）
redis.call('HINCRBY', note_hash, 'like_count', -1)
local count = tonumber(redis.call('HGET', note_hash, 'like_count')) or 0
if count < 0 then
    redis.call('HSET', note_hash, 'like_count', 0)
    count = 0
end

-- 作者获赞数 -1（不低于 0）
redis.call('HINCRBY', author_count_hash, 'liked_count', -1)
local author_liked = tonumber(redis.call('HGET', author_count_hash, 'liked_count')) or 0
if author_liked < 0 then
    redis.call('HSET', author_count_hash, 'liked_count', 0)
end

return count
