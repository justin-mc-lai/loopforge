-- 050: 需求来源快照的稳定外部链接（issue_source_links）与快照存储（issue_source_snapshots）
--
-- 说明：
-- - 一条本地需求最多对应一条外部来源链接；主键 issue_id 保证这一点。
-- - 稳定键是 provider + organization + space + work_item_type + external_id，
--   不含目标仓库：同一源单可以被不同本地项目交付，但只能链接到一个本地需求。
-- - external_id 只去空白、保留大小写。MySQL 默认的 utf8mb4_unicode_ci 比较
--   不区分大小写，会让 "AbC" 与 "abc" 共用一个唯一键；这一列因此显式使用
--   utf8mb4_bin，列级覆盖表默认排序规则。其他键列继续不区分大小写。
-- - 快照单独存表，issue payload 不携带快照，列表读取保持旧成本；详情读取再附加。
-- - 本脚本供运维预建或审计；gorm 的增量 AutoMigrate 也会补建同样两张表。
--   代码不写启动迁移，也不写 seed。已有安装需要执行本脚本后才能获得
--   external_id 的列级排序规则；AutoMigrate 只补建缺失的表。

CREATE TABLE IF NOT EXISTS issue_source_links (
  issue_id       VARCHAR(64)  NOT NULL,
  provider       VARCHAR(32)  NOT NULL,
  organization   VARCHAR(128) NOT NULL DEFAULT '',
  space          VARCHAR(128) NOT NULL DEFAULT '',
  work_item_type VARCHAR(32)  NOT NULL,
  external_id    VARCHAR(191) COLLATE utf8mb4_bin NOT NULL,
  created_at     DATETIME(3)  NULL,
  updated_at     DATETIME(3)  NULL,
  PRIMARY KEY (issue_id),
  UNIQUE KEY uq_issue_source_links_key (provider, organization, space, work_item_type, external_id)
) DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS issue_source_snapshots (
  issue_id   VARCHAR(64) NOT NULL,
  payload    JSON        NOT NULL,
  updated_at DATETIME(3) NULL,
  PRIMARY KEY (issue_id)
) DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci;
