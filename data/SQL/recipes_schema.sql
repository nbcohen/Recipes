CREATE DATABASE IF NOT EXISTS recipes
	CHARACTER SET utf8mb4
	COLLATE utf8mb4_unicode_ci;

USE recipes;

CREATE TABLE recipes (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	title VARCHAR(200) NOT NULL,
	description TEXT NULL,
	servings SMALLINT UNSIGNED NULL,
	prep_time_minutes SMALLINT UNSIGNED NULL,
	cook_time_minutes SMALLINT UNSIGNED NULL,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	PRIMARY KEY (id),
	INDEX idx_recipes_title (title)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ingredients (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	name VARCHAR(160) NOT NULL,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (id),
	UNIQUE KEY uq_ingredients_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE units (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	name VARCHAR(64) NOT NULL,
	abbreviation VARCHAR(16) NULL,
	PRIMARY KEY (id),
	UNIQUE KEY uq_units_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE recipe_ingredients (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	recipe_id BIGINT UNSIGNED NOT NULL,
	ingredient_id BIGINT UNSIGNED NOT NULL,
	unit_id BIGINT UNSIGNED NULL,
	quantity DECIMAL(12, 3) NULL,
	preparation_note VARCHAR(255) NULL,
	sort_order SMALLINT UNSIGNED NOT NULL,
	PRIMARY KEY (id),
	UNIQUE KEY uq_recipe_ingredients_order (recipe_id, sort_order),
	INDEX idx_recipe_ingredients_ingredient (ingredient_id),
	CONSTRAINT fk_recipe_ingredients_recipe
		FOREIGN KEY (recipe_id) REFERENCES recipes (id) ON DELETE CASCADE,
	CONSTRAINT fk_recipe_ingredients_ingredient
		FOREIGN KEY (ingredient_id) REFERENCES ingredients (id),
	CONSTRAINT fk_recipe_ingredients_unit
		FOREIGN KEY (unit_id) REFERENCES units (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE recipe_steps (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	recipe_id BIGINT UNSIGNED NOT NULL,
	step_number SMALLINT UNSIGNED NOT NULL,
	instruction TEXT NOT NULL,
	duration_minutes SMALLINT UNSIGNED NULL,
	PRIMARY KEY (id),
	UNIQUE KEY uq_recipe_steps_number (recipe_id, step_number),
	CONSTRAINT fk_recipe_steps_recipe
		FOREIGN KEY (recipe_id) REFERENCES recipes (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE recipe_comments (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	recipe_id BIGINT UNSIGNED NOT NULL,
	author_name VARCHAR(100) NOT NULL,
	body TEXT NOT NULL,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	PRIMARY KEY (id),
	INDEX idx_recipe_comments_recipe_created (recipe_id, created_at),
	CONSTRAINT fk_recipe_comments_recipe
		FOREIGN KEY (recipe_id) REFERENCES recipes (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE users (
	id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
	username VARCHAR(64) NOT NULL,
	password_hash VARCHAR(255) NOT NULL,
	first_name VARCHAR(100) NOT NULL,
	last_name VARCHAR(100) NOT NULL,
	role ENUM('user', 'admin') NOT NULL DEFAULT 'user',
	is_active BOOLEAN NOT NULL DEFAULT TRUE,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
	PRIMARY KEY (id),
	UNIQUE KEY uq_users_username (username),
	INDEX idx_users_role_active (role, is_active)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
