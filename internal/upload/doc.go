// Package upload 上传模块：图片/视频上传至 MinIO 对象存储。
//
// 本模块不直接拥有数据库表，主要封装 MinIO 客户端操作。
//
// 数据访问：
//   - MinIO：对象存储服务
//     - presigned PUT URL 生成（客户端直传，无需经过服务端）
//     - 回调确认上传完成后写入 t_note_image 记录
//
// 上传流程：
//   1. 客户端调用 POST /api/upload/presign 获取预签名 URL（有效期 10 分钟）
//   2. 客户端使用预签名 URL 直传 MinIO
//   3. 上传完成后调用 POST /api/upload/callback 通知服务端确认
//   4. 服务端写入 t_note_image 记录
//
// 上传限制：
//   - 单文件最大 10MB
//   - 单次最多 9 张图片
//   - 支持格式：jpg / jpeg / png / webp
package upload
