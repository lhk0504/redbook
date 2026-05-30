-- Consumer 取关缓存更新 Lua 脚本（原子操作）
-- KEYS[1] = user:following:{user_id}
-- KEYS[2] = user:followers:{target_id}
-- KEYS[3] = user:count:{user_id}
-- KEYS[4] = user:count:{target_id}
-- ARGV[1] = target_id
-- ARGV[2] = user_id

redis.call('ZREM', KEYS[1], ARGV[1])
redis.call('ZREM', KEYS[2], ARGV[2])

redis.call('HINCRBY', KEYS[3], 'following_count', -1)
if tonumber(redis.call('HGET', KEYS[3], 'following_count')) < 0 then
    redis.call('HSET', KEYS[3], 'following_count', 0)
end

redis.call('HINCRBY', KEYS[4], 'follower_count', -1)
if tonumber(redis.call('HGET', KEYS[4], 'follower_count')) < 0 then
    redis.call('HSET', KEYS[4], 'follower_count', 0)
end

return 1
