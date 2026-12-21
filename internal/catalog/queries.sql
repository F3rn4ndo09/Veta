-- name: ListCategories :many
SELECT * FROM categories
WHERE active OR sqlc.arg('include_inactive')::boolean
ORDER BY position, code;

-- name: GetCategory :one
SELECT * FROM categories WHERE id = $1;

-- name: LockCategory :one
SELECT * FROM categories WHERE id = $1 FOR UPDATE;

-- name: LockCategoryByCode :one
SELECT * FROM categories WHERE code = $1 FOR UPDATE;

-- name: InsertCategory :one
INSERT INTO categories (code, name, parent_id, position)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateCategory :one
UPDATE categories SET name = $2, position = $3, active = $4
WHERE id = $1
RETURNING *;

-- name: NextSkuSeq :one
-- The row lock taken by the UPDATE serializes SKU assignment per category.
UPDATE categories SET last_sku_seq = last_sku_seq + 1 WHERE id = $1 RETURNING last_sku_seq;

-- name: InsertProduct :one
INSERT INTO products (category_id, name, slug, description, item_type, unit, lead_time_days,
                      tax_rate, materials, dimensions, spaces, collections, published, shopify_id, sku_seq)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id;

-- name: GetProduct :one
SELECT p.*, c.code AS category_code
FROM products p JOIN categories c ON c.id = p.category_id
WHERE p.id = $1;

-- name: LockProduct :one
SELECT id FROM products WHERE id = $1 FOR UPDATE;

-- name: UpdateProduct :exec
UPDATE products
SET category_id = $2, name = $3, slug = $4, description = $5, item_type = $6, unit = $7,
    lead_time_days = $8, tax_rate = $9, materials = $10, dimensions = $11, spaces = $12,
    collections = $13, published = $14, active = $15, sku_seq = $16, updated_at = now()
WHERE id = $1;

-- name: ListVariants :many
SELECT * FROM variants WHERE product_id = $1 ORDER BY position, id;

-- name: GetVariant :one
SELECT * FROM variants WHERE id = $1;

-- name: LockVariant :one
SELECT * FROM variants WHERE id = $1 FOR UPDATE;

-- name: MaxVariantPosition :one
SELECT COALESCE(max(position), 0)::integer FROM variants WHERE product_id = $1;

-- name: SkuExists :one
SELECT EXISTS (SELECT 1 FROM variants WHERE sku = $1);

-- name: InsertVariant :one
INSERT INTO variants (product_id, sku, attributes, position, active, shopify_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateVariant :one
UPDATE variants SET sku = $2, attributes = $3, position = $4, active = $5
WHERE id = $1
RETURNING *;

-- name: SearchProducts :many
-- Patterns are already escaped LIKE patterns; an empty name_pattern disables the text filter.
SELECT p.id, p.name, p.slug, p.category_id, c.code AS category_code, c.name AS category_name,
       p.item_type, p.published, p.active, p.updated_at,
       (SELECT count(*) FROM variants v WHERE v.product_id = p.id)::integer AS variant_count,
       COALESCE((SELECT array_agg(v.sku ORDER BY v.position) FROM variants v WHERE v.product_id = p.id), '{}')::text[] AS skus
FROM products p JOIN categories c ON c.id = p.category_id
WHERE (sqlc.narg('category_id')::uuid IS NULL OR p.category_id = sqlc.narg('category_id'))
  AND (sqlc.narg('item_type')::text IS NULL OR p.item_type = sqlc.narg('item_type'))
  AND (sqlc.narg('published')::boolean IS NULL OR p.published = sqlc.narg('published'))
  AND (sqlc.narg('active')::boolean IS NULL OR p.active = sqlc.narg('active'))
  AND (sqlc.arg('name_pattern')::text = ''
       OR p.name ILIKE sqlc.arg('name_pattern')::text
       OR (sqlc.arg('slug_pattern')::text <> '' AND p.slug LIKE sqlc.arg('slug_pattern')::text)
       OR EXISTS (SELECT 1 FROM variants v WHERE v.product_id = p.id AND v.sku LIKE sqlc.arg('sku_pattern')::text))
ORDER BY p.name, p.id
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountProducts :one
SELECT count(*) FROM products p
WHERE (sqlc.narg('category_id')::uuid IS NULL OR p.category_id = sqlc.narg('category_id'))
  AND (sqlc.narg('item_type')::text IS NULL OR p.item_type = sqlc.narg('item_type'))
  AND (sqlc.narg('published')::boolean IS NULL OR p.published = sqlc.narg('published'))
  AND (sqlc.narg('active')::boolean IS NULL OR p.active = sqlc.narg('active'))
  AND (sqlc.arg('name_pattern')::text = ''
       OR p.name ILIKE sqlc.arg('name_pattern')::text
       OR (sqlc.arg('slug_pattern')::text <> '' AND p.slug LIKE sqlc.arg('slug_pattern')::text)
       OR EXISTS (SELECT 1 FROM variants v WHERE v.product_id = p.id AND v.sku LIKE sqlc.arg('sku_pattern')::text));

-- name: GetPriceList :one
SELECT * FROM price_lists WHERE code = $1;

-- name: InsertPrice :exec
INSERT INTO variant_prices (variant_id, price_list_id, price, valid_from, created_by)
VALUES ($1, $2, $3, $4, $5);

-- name: PriceOn :one
-- The price in force on a civil date: the row with the latest valid_from.
SELECT price, valid_from FROM variant_prices
WHERE variant_id = $1 AND price_list_id = $2 AND valid_from <= sqlc.arg('on')::date
ORDER BY valid_from DESC
LIMIT 1;

-- name: ProductPricesOn :many
-- Price in force of every variant of a product, per list, on a civil date.
SELECT DISTINCT ON (vp.variant_id, pl.code) vp.variant_id, pl.code AS list_code, vp.price
FROM variant_prices vp
JOIN price_lists pl ON pl.id = vp.price_list_id
JOIN variants v ON v.id = vp.variant_id
WHERE v.product_id = $1 AND vp.valid_from <= sqlc.arg('on')::date
ORDER BY vp.variant_id, pl.code, vp.valid_from DESC;

-- name: ListImages :many
SELECT * FROM product_images WHERE product_id = $1 ORDER BY position, id;

-- name: FileExists :one
SELECT EXISTS (SELECT 1 FROM files WHERE sha256 = $1);

-- name: NextImagePosition :one
SELECT (COALESCE(max(position), 0) + 1)::integer FROM product_images WHERE product_id = $1;

-- name: InsertImage :one
INSERT INTO product_images (product_id, variant_id, file_sha256, position, alt)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: SetImagePosition :exec
UPDATE product_images SET position = $2 WHERE id = $1;

-- name: GetImage :one
SELECT * FROM product_images WHERE id = $1;

-- name: DeleteImage :exec
DELETE FROM product_images WHERE id = $1;

-- name: ExportVariants :many
-- One row per variant with its PUBLICO price in force on a civil date.
SELECT v.sku, p.name AS product, c.code AS category, p.item_type, p.published,
       (SELECT vp.price FROM variant_prices vp JOIN price_lists pl ON pl.id = vp.price_list_id
        WHERE vp.variant_id = v.id AND pl.code = 'PUBLICO' AND vp.valid_from <= sqlc.arg('on')::date
        ORDER BY vp.valid_from DESC LIMIT 1)::numeric(18,2) AS price_publico
FROM variants v
JOIN products p ON p.id = v.product_id
JOIN categories c ON c.id = p.category_id
ORDER BY p.name, p.id, v.position, v.id;

-- name: ProductIDByShopifyID :one
SELECT id FROM products WHERE shopify_id = $1;

-- name: PriceHistory :many
SELECT pl.code AS list_code, vp.price, vp.valid_from, vp.created_at
FROM variant_prices vp
JOIN price_lists pl ON pl.id = vp.price_list_id
WHERE vp.variant_id = $1
ORDER BY vp.valid_from DESC, pl.code
LIMIT 500;

-- name: SearchVariants :many
-- Variants whose SKU or product name matches (escaped LIKE patterns), for
-- pickers: active ones first, then by product name.
SELECT v.id, v.sku, v.product_id, p.name AS product_name, p.item_type, (v.active AND p.active)::boolean AS active
FROM variants v JOIN products p ON p.id = v.product_id
WHERE v.sku LIKE sqlc.arg('sku_pattern')::text OR p.name ILIKE sqlc.arg('name_pattern')::text
ORDER BY (v.active AND p.active) DESC, p.name, v.position
LIMIT sqlc.arg('lim');
