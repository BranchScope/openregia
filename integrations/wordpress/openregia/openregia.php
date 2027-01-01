<?php
/**
 * Plugin Name:       OpenRegia
 * Plugin URI:        https://github.com/BranchScope/openregia
 * Description:       Your web radio in your site: player, schedule, podcasts, chart, events and latest tracks. One block, and you pick from a menu what it shows.
 * Version:           1.16.0
 * Requires at least: 6.9
 * Requires PHP:      8.1
 * Author:            OpenRegia
 * License:           GPL-2.0-or-later
 * License URI:       https://www.gnu.org/licenses/gpl-2.0.html
 * Text Domain:       openregia
 * Domain Path:       /languages
 * Update URI:        https://github.com/BranchScope/openregia
 */

defined( 'ABSPATH' ) || exit;

/** What can be shown, with the height it has until the station says how tall it really is. */
function openregia_kinds(): array {
	return array(
		'player'   => array( __( 'Player', 'openregia' ), 170 ),
		'bar'      => array( __( 'Player, as a thin bar', 'openregia' ), 84 ),
		'schedule' => array( __( 'Schedule of the week', 'openregia' ), 560 ),
		'podcasts' => array( __( 'Podcasts', 'openregia' ), 560 ),
		'chart'    => array( __( 'Weekly chart', 'openregia' ), 620 ),
		'events'   => array( __( 'Events', 'openregia' ), 420 ),
		'history'  => array( __( 'Latest tracks', 'openregia' ), 420 ),
		'requests' => array( __( 'Song requests', 'openregia' ), 560 ),
	);
}

/** The station, as it was found when its address was written: base, station, name. */
function openregia_station(): array {
	$o = get_option( 'openregia' );
	return is_array( $o ) && ! empty( $o['base'] ) && ! empty( $o['station'] ) ? $o : array();
}

// ---------------------------------------------------------------- the block and the shortcode

add_action( 'init', function () {
	load_plugin_textdomain( 'openregia', false, dirname( plugin_basename( __FILE__ ) ) . '/languages' );
	$version = get_file_data( __FILE__, array( 'v' => 'Version' ) )['v'];
	wp_register_script( 'openregia-view', plugins_url( 'view.js', __FILE__ ), array(), $version, array( 'strategy' => 'defer', 'in_footer' => true ) );
	wp_register_script( 'openregia-block', plugins_url( 'block.js', __FILE__ ), array( 'wp-blocks', 'wp-block-editor', 'wp-components', 'wp-element', 'wp-server-side-render' ), $version, true );
	register_block_type( __DIR__, array( 'render_callback' => fn( $a ) => openregia_show( $a, true ) ) );
	add_shortcode( 'openregia', fn( $a ) => openregia_show( (array) $a, false ) );
} );

/** The texts of the block come from here: one list to translate, and no second copy of it for the editor. */
add_action( 'enqueue_block_editor_assets', function () {
	$kinds = array();
	foreach ( openregia_kinds() as $id => $k ) {
		$kinds[] = array( 'value' => $id, 'label' => $k[0] );
	}
	wp_add_inline_script( 'openregia-block', 'window.openregiaBlock = ' . wp_json_encode( array(
		'kinds'    => $kinds,
		'themes'   => array(
			array( 'value' => '', 'label' => __( 'Light or dark, as each visitor prefers', 'openregia' ) ),
			array( 'value' => 'light', 'label' => __( 'Light', 'openregia' ) ),
			array( 'value' => 'dark', 'label' => __( 'Dark', 'openregia' ) ),
		),
		'show'     => __( 'What to show', 'openregia' ),
		'look'     => __( 'Look', 'openregia' ),
		'visitor'  => __( 'In the language of each visitor', 'openregia' ),
		'site'     => __( 'Otherwise it is in the language of this site.', 'openregia' ),
		'height'   => __( 'Height in pixels', 'openregia' ),
		'auto'     => __( 'Empty: as tall as it needs.', 'openregia' ),
		'other'    => __( 'Another station of the same server', 'openregia' ),
		'otherTip' => __( 'The last part of the address of its page. Empty: the station of this site.', 'openregia' ),
	) ) . ';', 'before' );
} );

/** What visitors see: a frame with a page of the station. Nothing else is loaded, from nobody else. */
function openregia_show( array $a, bool $block ): string {
	$o = openregia_station();
	if ( ! $o ) {
		if ( ! current_user_can( 'edit_posts' ) ) {
			return '';
		}
		$text = esc_html__( 'OpenRegia does not know which station to show yet.', 'openregia' );
		if ( current_user_can( 'manage_options' ) ) {
			$text .= ' <a href="' . esc_url( admin_url( 'options-general.php?page=openregia' ) ) . '">' . esc_html__( 'Write its address', 'openregia' ) . '</a>';
		}
		return '<p class="openregia-empty">' . $text . '</p>';
	}
	$a     = array_map( fn( $v ) => is_scalar( $v ) ? (string) $v : '', $a );
	$kinds = openregia_kinds();
	$show  = isset( $kinds[ $a['show'] ?? '' ] ) ? $a['show'] : 'player';
	$ask   = array( 'type' => $show );
	if ( in_array( $a['theme'] ?? '', array( 'light', 'dark' ), true ) ) {
		$ask['theme'] = $a['theme'];
	}
	if ( ( $a['lang'] ?? '' ) !== 'visitor' ) {
		$ask['lang'] = str_replace( '_', '-', determine_locale() );
	}
	if ( 'podcasts' === $show && absint( $a['podcast'] ?? 0 ) ) {
		$ask['podcast'] = absint( $a['podcast'] );
	}
	$own    = absint( $a['height'] ?? 0 );
	$other  = preg_match( '/^[a-z0-9_-]+$/', $a['station'] ?? '' ) ? $a['station'] : '';
	$name   = '' === $other || $other === $o['station'] ? $o['name'] : $other;
	$frame  = sprintf(
		'<iframe src="%s" title="%s" width="100%%" height="%d" style="border:0;display:block;width:100%%" loading="lazy" allow="autoplay"%s></iframe>',
		esc_url( $o['base'] . '/' . ( '' !== $other ? $other : $o['station'] ) . '/embed?' . http_build_query( $ask ) ),
		esc_attr( $kinds[ $show ][0] . ', ' . $name ),
		$own ? min( max( $own, 60 ), 5000 ) : $kinds[ $show ][1],
		$own ? '' : ' data-openregia'
	);
	wp_enqueue_script( 'openregia-view' );
	return '<div ' . ( $block ? get_block_wrapper_attributes() : 'class="openregia"' ) . '>' . $frame . '</div>';
}

// ---------------------------------------------------------------- Settings > OpenRegia

add_action( 'admin_menu', function () {
	add_options_page( 'OpenRegia', 'OpenRegia', 'manage_options', 'openregia', 'openregia_page' );
} );

add_filter( 'plugin_action_links_' . plugin_basename( __FILE__ ), function ( $links ) {
	return array_merge( array( '<a href="' . esc_url( admin_url( 'options-general.php?page=openregia' ) ) . '">' . esc_html__( 'Settings', 'openregia' ) . '</a>' ), $links );
} );

/** What to do and where, for who has just turned it on. */
add_action( 'admin_notices', function () {
	$here = get_current_screen();
	if ( openregia_station() || ! current_user_can( 'manage_options' ) || ! $here || ! in_array( $here->id, array( 'plugins', 'dashboard' ), true ) ) {
		return;
	}
	printf( '<div class="notice notice-info"><p>%s <a href="%s">%s</a></p></div>', esc_html__( 'OpenRegia does not know which station to show yet.', 'openregia' ), esc_url( admin_url( 'options-general.php?page=openregia' ) ), esc_html__( 'Write its address', 'openregia' ) );
} );

/** Asks the station something. Only an administrator gets here, and the address is the one they wrote. */
function openregia_ask( string $url, array $headers = array() ) {
	return wp_remote_get( $url, array( 'timeout' => 10, 'redirection' => 3, 'headers' => $headers, 'limit_response_size' => 2 * MB_IN_BYTES ) );
}

/** The address as it is written in the bar of a browser becomes the server and the station. */
function openregia_find( string $address ) {
	$address = trim( $address );
	$u       = wp_parse_url( preg_match( '~^https?://~i', $address ) ? $address : 'https://' . $address );
	if ( empty( $u['host'] ) || ! preg_match( '/^[a-z0-9.:\[\]-]+$/i', $u['host'] ) ) {
		return new WP_Error( 'openregia', __( 'This is not an address. Open the page of your station in a browser and copy what is in the address bar.', 'openregia' ) );
	}
	$base = strtolower( $u['scheme'] . '://' . $u['host'] ) . ( isset( $u['port'] ) ? ':' . $u['port'] : '' );
	$name = strtolower( explode( '/', trim( $u['path'] ?? '', '/' ) )[0] );
	if ( '' === $name ) { // only the server: fine when it has one station, or one that is its home page
		$r = openregia_ask( $base . '/api/status' );
		if ( is_wp_error( $r ) ) {
			return new WP_Error( 'openregia', __( 'Nobody answers at this address. Check that it opens in a browser.', 'openregia' ) . ' (' . $r->get_error_message() . ')' );
		}
		$name = json_decode( wp_remote_retrieve_body( $r ), true )['home_station'] ?? '';
		if ( '' === $name ) {
			$all = json_decode( wp_remote_retrieve_body( openregia_ask( $base . '/api/public/stations' ) ), true );
			$all = array_filter( array_map( fn( $s ) => $s['nowplaying']['station']['short_name'] ?? '', is_array( $all ) ? $all : array() ) );
			if ( count( $all ) > 1 ) {
				/* translators: %s: the addresses of the stations */
				return new WP_Error( 'openregia', sprintf( __( 'There is more than one station here. Write the address of yours: %s', 'openregia' ), implode( ', ', array_map( fn( $s ) => $base . '/' . $s, $all ) ) ) );
			}
			$name = (string) reset( $all );
		}
	}
	if ( ! preg_match( '/^[a-z0-9_-]+$/', $name ) ) {
		return new WP_Error( 'openregia', __( 'There is no station at this address.', 'openregia' ) );
	}
	$r = openregia_ask( $base . '/api/public/' . $name );
	if ( is_wp_error( $r ) ) {
		return new WP_Error( 'openregia', __( 'Nobody answers at this address. Check that it opens in a browser.', 'openregia' ) . ' (' . $r->get_error_message() . ')' );
	}
	$found = json_decode( wp_remote_retrieve_body( $r ), true )['nowplaying']['station']['name'] ?? '';
	if ( '' === $found ) {
		if ( 200 === wp_remote_retrieve_response_code( openregia_ask( $base . '/api/public/' . $name . '/nowplaying' ) ) ) {
			return new WP_Error( 'openregia', __( 'The page of this station is closed. In OpenRegia open Station > Public page and turn it on, then come back here.', 'openregia' ) );
		}
		return new WP_Error( 'openregia', __( 'There is no station at this address.', 'openregia' ) );
	}
	return array( 'base' => $base, 'station' => $name, 'name' => sanitize_text_field( $found ) );
}

/** What would keep the station from being seen, although its address is right. */
function openregia_obstacles( array $o ): array {
	$out = array();
	if ( str_starts_with( $o['base'], 'http://' ) && str_starts_with( home_url(), 'https://' ) ) {
		$out[] = __( 'Your site has the padlock (HTTPS) and the address of the station does not: browsers will not show it. Give the station a domain, in OpenRegia under System > Settings, and write that address here.', 'openregia' );
	}
	$r = openregia_ask( $o['base'] . '/' . $o['station'] . '/embed?type=player', array( 'Referer' => home_url( '/' ), 'Sec-Fetch-Dest' => 'iframe' ) );
	if ( ! is_wp_error( $r ) && ! str_contains( wp_remote_retrieve_body( $r ), 'name="openregia-build"' ) ) {
		/* translators: %s: the name of this site, as example.com */
		$out[] = sprintf( __( 'The station only lets the sites it chose show it. In OpenRegia open Station > Settings, under On the sites of others, and add: %s', 'openregia' ), wp_parse_url( home_url(), PHP_URL_HOST ) );
	}
	return $out;
}

add_action( 'admin_post_openregia', function () {
	if ( ! current_user_can( 'manage_options' ) ) {
		wp_die( esc_html__( 'You cannot do this.', 'openregia' ), 403 );
	}
	check_admin_referer( 'openregia' );
	$address = sanitize_text_field( wp_unslash( $_POST['address'] ?? '' ) );
	$found   = '' === $address ? array() : openregia_find( $address );
	$say     = array( 'address' => $address, 'bad' => is_wp_error( $found ) ? $found->get_error_message() : '' );
	if ( ! is_wp_error( $found ) ) {
		update_option( 'openregia', $found );
		$say['saved'] = true;
	}
	set_transient( 'openregia_said_' . get_current_user_id(), $say, 60 );
	wp_safe_redirect( admin_url( 'options-general.php?page=openregia' ) );
	exit;
} );

function openregia_page(): void {
	$o   = openregia_station();
	$key = 'openregia_said_' . get_current_user_id();
	$say = get_transient( $key );
	$say = is_array( $say ) ? $say : array();
	delete_transient( $key );
	$address = ! empty( $say['bad'] ) ? $say['address'] : ( $o ? $o['base'] . '/' . $o['station'] : '' );
	echo '<div class="wrap"><h1>OpenRegia</h1>';
	if ( ! empty( $say['bad'] ) ) {
		echo '<div class="notice notice-error" role="alert"><p>' . esc_html( $say['bad'] ) . '</p></div>';
	} elseif ( $o && ! empty( $say['saved'] ) ) {
		/* translators: %s: the name of the station */
		echo '<div class="notice notice-success" role="status"><p>' . esc_html( sprintf( __( 'Found: %s. You can put it in your pages.', 'openregia' ), $o['name'] ) ) . '</p></div>';
	}
	foreach ( $o ? openregia_obstacles( $o ) : array() as $x ) {
		echo '<div class="notice notice-warning"><p>' . esc_html( $x ) . '</p></div>';
	}
	echo '<p>' . esc_html__( 'Your web radio in the pages of this site: player, schedule, podcasts, chart, events and latest tracks.', 'openregia' ) . '</p>';
	echo '<form method="post" action="' . esc_url( admin_url( 'admin-post.php' ) ) . '"><input type="hidden" name="action" value="openregia">';
	wp_nonce_field( 'openregia' );
	echo '<table class="form-table" role="presentation"><tr><th scope="row"><label for="openregia-address">' . esc_html__( 'Address of the station', 'openregia' ) . '</label></th><td>';
	echo '<input id="openregia-address" name="address" type="text" inputmode="url" class="regular-text" required placeholder="https://radio.example.com/station" aria-describedby="openregia-tip" value="' . esc_attr( $address ) . '">';
	echo '<p class="description" id="openregia-tip">' . esc_html__( 'Open the public page of your station and copy its address. It is asked only once.', 'openregia' ) . '</p></td></tr></table>';
	submit_button( $o ? __( 'Save', 'openregia' ) : __( 'Find the station', 'openregia' ) );
	echo '</form>';
	if ( ! $o ) {
		echo '</div>';
		return;
	}
	echo '<h2>' . esc_html__( 'How to put it in a page', 'openregia' ) . '</h2><p>' . esc_html__( 'Edit a page, press +, look for OpenRegia, and pick from the menu what it shows.', 'openregia' ) . '</p>';
	echo '<p>' . esc_html__( 'With an old theme or another editor, write one of these instead:', 'openregia' ) . '</p><table class="widefat striped" style="max-width:40rem"><tbody>';
	foreach ( openregia_kinds() as $id => $k ) {
		echo '<tr><td>' . esc_html( $k[0] ) . '</td><td><code>[openregia show="' . esc_html( $id ) . '"]</code></td></tr>';
	}
	echo '</tbody></table><p class="description">' . esc_html__( 'You can add theme="dark" or theme="light", height="400", lang="visitor" for the language of each visitor, and podcast="3" for one podcast alone.', 'openregia' ) . '</p>';
	echo '<h2>' . esc_html__( 'How it looks', 'openregia' ) . '</h2><div style="max-width:40rem">' . openregia_show( array(), false ) . '</div></div>'; // phpcs:ignore WordPress.Security.EscapeOutput -- made above, already escaped
}

/** A piece of text for the privacy notice of the site, where WordPress collects them. */
add_action( 'admin_init', function () {
	$o = openregia_station();
	if ( $o ) {
		/* translators: 1: the name of the station, 2: the address of its server */
		$text = sprintf( __( 'The pages with the radio show a piece of the site of %1$s. To do it, the browser of the visitor connects to %2$s, which receives its address on the internet as any site does. What happens there is written in the privacy notice of the station.', 'openregia' ), $o['name'], $o['base'] );
		wp_add_privacy_policy_content( 'OpenRegia', '<p>' . esc_html( $text ) . '</p>' );
	}
} );
