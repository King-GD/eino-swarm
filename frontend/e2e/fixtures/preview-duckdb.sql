-- Run in this directory with duckdb -batch :memory: < preview-duckdb.sql
ATTACH 'preview.duckdb' AS fixture (BLOCK_SIZE 16384);
USE fixture;
CREATE TABLE records AS SELECT i + 9007199254740993 AS id,
  CASE WHEN i = 0 THEN '<em>数据</em>' ELSE 'item ' || i END AS label,
  NULL::INTEGER AS missing, repeat('x', 600) AS long_text
  FROM range(53) t(i);
CREATE TABLE vacant (amount DECIMAL(10,2));
CREATE SCHEMA "other.schema";
CREATE TABLE "other.schema"."quoted""table" AS SELECT DATE '2025-04-02' AS "date""field";
CREATE VIEW excluded AS SELECT * FROM records;
ATTACH 'preview-empty.duckdb' AS legacy (BLOCK_SIZE 16384, STORAGE_VERSION 'v1.2.0');
CREATE VIEW legacy.main.only_view AS SELECT 1;

ATTACH 'preview-updated.duckdb' AS updated (BLOCK_SIZE 16384);
CREATE TABLE updated.main.added AS SELECT 42 AS value;
CREATE TABLE updated.main.records AS SELECT 'changed ' || i AS label FROM range(53) t(i);
