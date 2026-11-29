-- Allow an explicit unpublish state without deleting the remote product.
ALTER TABLE woocommerce_product_map
  MODIFY status ENUM('pending','published','updated','failed','unpublished') NOT NULL DEFAULT 'pending';
