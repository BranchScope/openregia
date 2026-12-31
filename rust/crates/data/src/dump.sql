-- Writes a database the way schema.sql is written: psql -At -f dump.sql
SELECT coalesce(string_agg(q, E'\n'), '') FROM (
  SELECT format(E'CREATE TABLE %I (\n%s%s\n);', c.relname, (
    SELECT string_agg(format('    %I ', a.attname) || CASE
        WHEN pg_get_expr(d.adbin, d.adrelid) LIKE 'nextval(%' THEN 'bigserial'
        ELSE format_type(a.atttypid, a.atttypmod) || coalesce(' DEFAULT ' || pg_get_expr(d.adbin, d.adrelid), '') || CASE WHEN a.attnotnull THEN ' NOT NULL' ELSE '' END
      END, E',\n' ORDER BY a.attnum)
    FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped),
    coalesce((SELECT E',\n    ' || pg_get_constraintdef(p.oid) FROM pg_constraint p WHERE p.conrelid = c.oid AND p.contype = 'p'), '')) AS q
  FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = current_schema()::regnamespace ORDER BY c.relname) t;
SELECT replace(replace(pg_get_indexdef(i.indexrelid), ' ON ' || n.nspname || '.', ' ON '), ' USING btree', '') || ';'
  FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = current_schema() AND NOT i.indisprimary AND NOT EXISTS (SELECT FROM pg_constraint x WHERE x.conindid = i.indexrelid AND x.contype = 'u') ORDER BY c.relname;
SELECT format('ALTER TABLE %I ADD CONSTRAINT %I %s;', c.relname, x.conname, pg_get_constraintdef(x.oid))
  FROM pg_constraint x JOIN pg_class c ON c.oid = x.conrelid WHERE x.connamespace = current_schema()::regnamespace AND x.contype IN ('f', 'u', 'c') ORDER BY x.contype DESC, c.relname, x.conname;
