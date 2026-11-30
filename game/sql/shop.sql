CREATE TABLE IF NOT EXISTS `user_shop` (
  `id`          BIGINT NOT NULL COMMENT '主键id',
  `userId`      BIGINT NOT NULL DEFAULT 0 COMMENT '玩家id',
  `shopId`      INT    NOT NULL DEFAULT 0 COMMENT '商品id',
  `buyCount`    INT    NOT NULL DEFAULT 0 COMMENT '已购买次数',
  `lastBuyTime` BIGINT NOT NULL DEFAULT 0 COMMENT '最近购买时间',
  `createTime`  BIGINT NOT NULL DEFAULT 0 COMMENT '创建时间',
  `updateTime`  BIGINT NOT NULL DEFAULT 0 COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_userId_shopId` (`userId`, `shopId`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='玩家商品购买记录';
