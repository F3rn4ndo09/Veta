-- Read-only queries behind the published catalog snapshot. Only what is
-- published may be selected here: never costs, balances per bodega, third
-- parties or users.

-- name: PubCategories :many
SELECT c.code, c.name, c.position, p.code AS parent_code
FROM categories c
LEFT JOIN categories p ON p.id = c.parent_id
WHERE c.active
ORDER BY c.position, c.code;

-- name: PubProducts :many
SELECT p.id, p.slug, p.name, p.description, c.code AS category_code, p.materials,
       p.dimensions, p.spaces, p.collections, p.item_type, p.lead_time_days
FROM products p
JOIN categories c ON c.id = p.category_id
WHERE p.published AND p.active AND p.item_type IN ('stock', 'bajo_pedido')
ORDER BY p.slug;

-- name: PubVariants :many
-- Active variants of published products with their current public price;
-- a variant with no price on that date is not offered.
SELECT v.id, v.product_id, v.sku, v.attributes, pr.price
FROM variants v
JOIN products p ON p.id = v.product_id
JOIN LATERAL (
    SELECT vp.price FROM variant_prices vp
    JOIN price_lists pl ON pl.id = vp.price_list_id
    WHERE vp.variant_id = v.id AND pl.code = 'PUBLICO' AND vp.valid_from <= sqlc.arg(on_date)::date
    ORDER BY vp.valid_from DESC
    LIMIT 1
) pr ON true
WHERE v.active AND p.published AND p.active AND p.item_type IN ('stock', 'bajo_pedido')
ORDER BY v.product_id, v.position, v.sku;

-- name: PubSedes :many
SELECT code FROM sedes WHERE active ORDER BY code;

-- name: PubStock :many
-- On-hand stock per variant and sede, summed over the sede's active bodegas.
SELECT b.variant_id, s.code AS sede_code, sum(b.on_hand)::numeric AS on_hand
FROM stock_balances b
JOIN bodegas bo ON bo.id = b.bodega_id
JOIN sedes s ON s.id = bo.sede_id
WHERE bo.active AND s.active AND b.variant_id = ANY(sqlc.arg(variant_ids)::uuid[])
GROUP BY b.variant_id, s.code;

-- name: PubImages :many
SELECT pi.product_id, pi.file_sha256, f.width, f.height, pi.alt, v.sku AS variant_sku
FROM product_images pi
JOIN products p ON p.id = pi.product_id
JOIN files f ON f.sha256 = pi.file_sha256
LEFT JOIN variants v ON v.id = pi.variant_id AND v.active
WHERE p.published AND p.active AND p.item_type IN ('stock', 'bajo_pedido')
ORDER BY pi.product_id, pi.position, pi.id;

-- name: IsPublishedImage :one
-- True when the file is an image of a product the snapshot would offer:
-- published, active, of a public item type and with a priced active variant.
SELECT EXISTS (
    SELECT 1 FROM product_images pi
    JOIN products p ON p.id = pi.product_id
    WHERE pi.file_sha256 = sqlc.arg(sha256)
      AND p.published AND p.active AND p.item_type IN ('stock', 'bajo_pedido')
      AND EXISTS (
          SELECT 1 FROM variants v
          JOIN variant_prices vp ON vp.variant_id = v.id
          JOIN price_lists pl ON pl.id = vp.price_list_id
          WHERE v.product_id = p.id AND v.active AND pl.code = 'PUBLICO'
            AND vp.valid_from <= sqlc.arg(on_date)::date
      )
)::boolean;
