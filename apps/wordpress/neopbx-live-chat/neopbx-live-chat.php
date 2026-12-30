<?php
/**
 * Plugin Name:       NeoPBX live chat
 * Plugin URI:        https://docs.neopbx.org
 * Description:       Puts the live chat of your NeoPBX phone system on your website.
 * Version:           0.0.0
 * Requires at least: 6.5
 * Requires PHP:      7.4
 * Author:            NeoPBX
 * Author URI:        https://neopbx.org
 * License:           AGPL-3.0-or-later
 * License URI:       https://www.gnu.org/licenses/agpl-3.0.html
 * Text Domain:       neopbx-live-chat
 * Domain Path:       /languages
 *
 * The plugin prints the widget's embed code (docs/live-chat.md in NeoPBX) on
 * the pages of the site and does nothing else: the visitor's browser talks to
 * the phone system, not to WordPress.
 */

namespace NeoPBX\LiveChat;

defined( 'ABSPATH' ) || exit;

const OPTION = 'neopbx_live_chat';
const PAGE   = 'neopbx-live-chat';

/** The stored settings: the script's address, the widget's key and the pages without the chat. */
function settings(): array {
	$s = get_option( OPTION );
	$s = is_array( $s ) ? $s : array();
	return array(
		'src'  => (string) ( $s['src'] ?? '' ),
		'key'  => (string) ( $s['key'] ?? '' ),
		'hide' => array_map( 'intval', (array) ( $s['hide'] ?? array() ) ),
	);
}

/**
 * Reads the script's address and the key out of the embed code. Only an https
 * address that ends in the widget's own path counts (http on this machine, to
 * try it out), so nothing else can be put on the site here.
 */
function read_code( string $code ): ?array {
	if ( ! preg_match( '/\bsrc\s*=\s*["\']([^"\']+)["\']/', $code, $src ) ||
		! preg_match( '/\bdata-neopbx-widget\s*=\s*["\']([A-Za-z0-9_-]{1,64})["\']/', $code, $key ) ) {
		return null;
	}
	$local = '(?:localhost|127\.0\.0\.1)';
	if ( ! preg_match( '~^(?:https://[a-z0-9.-]+|http://' . $local . ')(?::\d{1,5})?(?:/[A-Za-z0-9._/-]*)?/widget/v1/widget\.js$~i', $src[1] ) ) {
		return null;
	}
	return array( 'src' => $src[1], 'key' => $key[1] );
}

/** The embed code as NeoPBX shows it. */
function code( array $s ): string {
	return '' === $s['key'] ? '' : '<script src="' . $s['src'] . '" data-neopbx-widget="' . $s['key'] . '" async></script>';
}

/** Checks what the settings page sent; an embed code that is none keeps the one before. */
function sanitize( $in ): array {
	$in  = is_array( $in ) ? $in : array();
	$new = settings();
	if ( isset( $in['code'] ) ) {
		$code = trim( (string) $in['code'] );
		$read = '' === $code ? array( 'src' => '', 'key' => '' ) : read_code( $code );
		if ( null === $read ) {
			add_settings_error( OPTION, 'code', __( 'This is not the embed code of a NeoPBX widget.', 'neopbx-live-chat' ) );
		} else {
			$new = array_merge( $new, $read );
		}
		$new['hide'] = array_values( array_filter( array_map( 'absint', (array) ( $in['hide'] ?? array() ) ) ) );
	}
	return $new;
}

add_action(
	'wp_enqueue_scripts',
	function () {
		$s = settings();
		if ( '' === $s['key'] || ( $s['hide'] && is_page( $s['hide'] ) ) ) {
			return;
		}
		// No version in the address: the phone system says itself how long the script is good for
		wp_enqueue_script( PAGE, $s['src'], array(), null, array( 'in_footer' => true, 'strategy' => 'async' ) );
	}
);

add_filter(
	'script_loader_tag',
	function ( $tag, $handle ) {
		if ( PAGE !== $handle ) {
			return $tag;
		}
		return str_replace( ' src=', ' data-neopbx-widget="' . esc_attr( settings()['key'] ) . '" src=', $tag );
	},
	10,
	2
);

add_action(
	'admin_init',
	function () {
		register_setting( PAGE, OPTION, array( 'type' => 'array', 'sanitize_callback' => __NAMESPACE__ . '\sanitize' ) );
	}
);

add_action(
	'admin_menu',
	function () {
		add_options_page( 'NeoPBX live chat', 'NeoPBX live chat', 'manage_options', PAGE, __NAMESPACE__ . '\page' );
	}
);

add_filter(
	'plugin_action_links_' . plugin_basename( __FILE__ ),
	function ( $links ) {
		array_unshift( $links, '<a href="' . esc_url( admin_url( 'options-general.php?page=' . PAGE ) ) . '">' . esc_html( __( 'Settings' ) ) . '</a>' );
		return $links;
	}
);

/** The origin of this site, as the widget's list of websites in NeoPBX takes it. */
function site_origin(): string {
	$u = wp_parse_url( home_url() );
	return $u['scheme'] . '://' . $u['host'] . ( isset( $u['port'] ) ? ':' . $u['port'] : '' );
}

function page(): void {
	if ( ! current_user_can( 'manage_options' ) ) {
		return;
	}
	$s = settings();
	?>
	<div class="wrap">
		<h1>NeoPBX live chat</h1>
		<form method="post" action="options.php">
			<?php settings_fields( PAGE ); ?>
			<table class="form-table" role="presentation">
				<tr>
					<th scope="row"><label for="neopbx-code"><?php esc_html_e( 'Embed code', 'neopbx-live-chat' ); ?></label></th>
					<td>
						<textarea id="neopbx-code" name="<?php echo esc_attr( OPTION ); ?>[code]" rows="4" class="large-text code" spellcheck="false" aria-describedby="neopbx-code-help"><?php echo esc_textarea( code( $s ) ); ?></textarea>
						<p class="description" id="neopbx-code-help">
							<?php esc_html_e( 'NeoPBX shows it under Live chat, in the menu of your widget. Paste it here.', 'neopbx-live-chat' ); ?>
							<br>
							<?php
							/* translators: %s: the address of this website */
							echo wp_kses( sprintf( __( 'The widget must list this website: %s', 'neopbx-live-chat' ), '<code>' . esc_html( site_origin() ) . '</code>' ), array( 'code' => array() ) );
							?>
						</p>
					</td>
				</tr>
				<tr>
					<th scope="row"><label for="neopbx-hide"><?php esc_html_e( 'Pages without the chat', 'neopbx-live-chat' ); ?></label></th>
					<td>
						<select id="neopbx-hide" name="<?php echo esc_attr( OPTION ); ?>[hide][]" multiple size="8">
							<?php foreach ( get_pages() as $p ) : ?>
								<option value="<?php echo (int) $p->ID; ?>" <?php selected( in_array( $p->ID, $s['hide'], true ) ); ?>><?php echo esc_html( get_the_title( $p ) ); ?></option>
							<?php endforeach; ?>
						</select>
					</td>
				</tr>
			</table>
			<?php submit_button(); ?>
		</form>
	</div>
	<?php
}
