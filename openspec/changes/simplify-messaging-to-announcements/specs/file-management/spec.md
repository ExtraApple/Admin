## MODIFIED Requirements

### Requirement: 消息图片专用用途与可见性
系统 SHALL 支持内部消息调用的专用 JPEG、PNG、WebP 临时图片用途，并按公告当前可见性与用户收件箱保留窗口控制读取；该能力 SHALL NOT 放宽普通管理员文件入口的拒绝策略。已登记pending/dead清理的图片 SHALL 拒绝新的绑定与读取资格查询。

#### Scenario: 临时消息图片绑定
- **WHEN** 图片通过完整格式、大小和尺寸验证且在 15 分钟绑定期内被公告创建、编辑或发布引用
- **THEN** Files SHALL 在同一事务中绑定当前操作者持有的临时记录到逻辑消息
- **AND** 过期、已绑定或不属于操作者的记录 SHALL 被拒绝
- **AND** Files SHALL 在与清理登记一致的短事务行锁协议内检查无pending/dead清理记录，不能使用过时请求时间绕过绑定期

#### Scenario: 消息图片读取和审计
- **WHEN** 用户读取消息图片
- **THEN** Files SHALL 先验证公告当前可见性（处于用户 100 条收件箱保留窗口内且有效状态为 `published`）并只返回规范 MIME 的图片
- **AND** 响应和 Audit metadata SHALL NOT 包含图片内容、MinIO bucket、object key、签名 URL、存储凭据或解析器原始错误

#### Scenario: 通过管理员消息图片入口上传
- **WHEN** 具备公告管理权限的管理员通过 `POST /api/admin/messages/images` 上传 JPEG、PNG 或 WebP
- **AND** 图片通过完整解码、大小、格式和尺寸验证
- **THEN** Files SHALL 创建带消息图片用途、上传者引用和 15 分钟绑定时限的临时 File Record
- **AND** 临时记录 SHALL NOT 具有消息所有者引用，普通管理员文件上传接口 SHALL NOT 接受该图片，且系统不再开放普通用户消息图片上传入口 `POST /api/user/messages/images`

#### Scenario: 普通文件入口上传图片保持拒绝
- **WHEN** 客户端通过 `POST /api/admin/files` 上传 JPEG、PNG、WebP、SVG 或其他图片
- **THEN** 系统 SHALL 保持 HTTP 415 拒绝行为
- **AND** 系统 SHALL NOT 因消息图片用途写入普通文件记录

#### Scenario: 临时图片过期清理
- **WHEN** 临时消息图片超过 15 分钟绑定时限且尚未绑定
- **THEN** Files SHALL 在有界后台任务中先持久化清理队列，再删除受信范围内对象
- **AND** 对象删除全部成功或确认不存在后 SHALL 同事务物理删除File Record和队列
- **AND** 对象删除失败 SHALL 保留可定位记录，按有限重试与dead规则处理，不保证到期瞬间完成存储删除

#### Scenario: 消息图片不可见时拒绝读取
- **WHEN** 关联公告已撤销、已过期、已滑出用户的 100 条收件箱保留窗口，或用户不再符合动态受众
- **THEN** Files SHALL 拒绝图片读取
- **AND** 系统 SHALL NOT 返回图片内容或存储状态

#### Scenario: 消息图片安全审计
- **WHEN** 消息图片验证成功或因大小、格式、解码、尺寸策略被拒绝
- **THEN** Audit metadata SHALL 记录用途、清洗文件名、大小、声明 MIME、检测 MIME、`accepted`/`rejected` 结果和策略版本或稳定原因码
- **AND** metadata SHALL NOT 记录图片内容、object key、签名 URL、MinIO 凭据或解析器原始错误

#### Scenario: 清理登记先于绑定提交
- **WHEN** 清理登记已提交且后续绑定或读取资格查询开始
- **THEN** Files SHALL 拒绝该图片的新绑定与读取
- **AND** 系统 SHALL NOT 宣称能撤回此前已交付的reader

#### Scenario: 绑定先于清理登记提交
- **WHEN** 合法绑定先提交，清理随后重新检查同一File Record
- **THEN** Files SHALL NOT 登记或删除已绑定图片
- **AND** 多图片绑定 SHALL 保持消息外层事务原子性和稳定ID锁顺序
