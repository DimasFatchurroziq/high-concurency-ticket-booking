-- KEYS[1]: stock:category:{category_id}
-- ARGV[1]: requested quantity (integer > 0)

local stock_key = KEYS[1]
local requested_qty = tonumber(ARGV[1])

if not requested_qty or requested_qty <= 0 then
    return -3 -- Invalid quantity
end

local current_stock = tonumber(redis.call('GET', stock_key) or "-1")

if current_stock == -1 then
    return -2 -- Key belum di-warmup (Event belum published)
elseif current_stock < requested_qty then
    return -1 -- Stok tidak mencukupi (Sold Out)
else
    return redis.call('DECRBY', stock_key, requested_qty)
end
