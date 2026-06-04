package redis_lock

// LuaLock 可重入加锁脚本
// KEYS[1] = 锁的 key
// ARGV[1] = 过期时间（毫秒）
// ARGV[2] = 持有者 token（field）
//
// 返回:
//
//	-1  → 加锁成功（首次获取 或 重入成功）
//	ttl  → 加锁失败，返回锁剩余存活时间（毫秒）
const LuaLockWithExp = `
if (redis.call('exists', KEYS[1]) == 0) then
    redis.call('hincrby', KEYS[1], ARGV[2], 1);
    redis.call('pexpire', KEYS[1], ARGV[1]);
    return nil;
end;
if (redis.call('hexists', KEYS[1], ARGV[2]) == 1) then
    redis.call('hincrby', KEYS[1], ARGV[2], 1);
    redis.call('pexpire', KEYS[1], ARGV[1]);
    return nil;
end;
return redis.call('pttl', KEYS[1]);
`
const RenewScript = `
-- KEYS[1] = 锁的 key
-- ARGV[1] = 新的过期时间（默认 30000 毫秒）
-- ARGV[2] = 当前线程的 field，即 "clientId:threadId"

-- 只有这个 field 还存在（锁仍属于当前线程），才续期
if (redis.call('hexists', KEYS[1], ARGV[2]) == 1) then
    redis.call('pexpire', KEYS[1], ARGV[1]);
    return 1;   -- 续期成功
end;
return 0;       -- field 已消失，说明锁被释放了，不再续期
`

const UnlockScript = `
-- KEYS[1]：锁的 key，例如 "myLock"
-- KEYS[2]：Redisson 内部定义的释放通知频道，类似 "redisson_lock__channel:{myLock}"
-- ARGV[1]：发布到频道中的消息内容（一般是 0）
-- ARGV[2]：锁的续期时间（如果锁曾经有看门狗，这个值通常是 30000，否则可能是 0）
-- ARGV[3]：当前线程的唯一 field，即 "客户端ID:线程ID"

if (redis.call('hexists',KEYS[1],ARGV[3]) == 0) then
    return nil
end;

-- 2. 将重入计数减 1
local counter = redis.call('hincrby', KEYS[1], ARGV[3], -1);


-- 3. 如果减 1 后计数还大于 0，说明还有重入层次，锁仍被当前线程持有
if (counter > 0) then
    -- 只需重置锁的过期时间（如果 ARGV[2] > 0 的话），然后返回 0 表示“解锁了一层但未完全释放”
    redis.call('pexpire', KEYS[1], ARGV[2]);
    return 0;
else
-- 4. 计数归零，说明锁已完全释放
    -- 删除整个锁的 key
    redis.call('del', KEYS[1]);
    -- 向频道发布一条消息，唤醒所有正在等待该锁的线程
    redis.call('publish', KEYS[2], ARGV[1]);
    return 1; -- 返回 1 表示锁已完全释放
end;
`
