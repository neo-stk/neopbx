<?php
// Runs the plugin without WordPress: php check.php <settings page's code>.
// Prints what the plugin keeps of the code and the tag it puts on a page, as
// JSON. console/routes/livechat/wordpress_test.go calls it.
define( 'ABSPATH', '/' );
$option = false;
$hooks  = array();
$script = array();
function get_option() { return $GLOBALS['option']; }
function add_action( $name, $f ) { $GLOBALS['hooks'][ $name ] = $f; }
function add_filter( $name, $f ) { $GLOBALS['hooks'][ $name ] = $f; }
function plugin_basename( $f ) { return basename( $f ); }
function add_settings_error() {}
function __( $s ) { return $s; }
function esc_attr( $s ) { return htmlspecialchars( $s, ENT_QUOTES ); }
function absint( $n ) { return abs( (int) $n ); }
function is_page( $ids ) { return in_array( 7, $ids, true ); }
function wp_enqueue_script( $handle, $src ) { $GLOBALS['script'] = array( $handle, $src ); }
require __DIR__ . '/neopbx-live-chat/neopbx-live-chat.php';

function tag() {
	global $hooks, $script;
	$script = array();
	$hooks['wp_enqueue_scripts']();
	return $script ? $hooks['script_loader_tag']( '<script async src="' . esc_attr( $script[1] ) . '"></script>', $script[0] ) : '';
}
$option = NeoPBX\LiveChat\sanitize( array( 'code' => $argv[1] ) );
$out    = array( 'kept' => $option, 'tag' => tag(), 'code' => NeoPBX\LiveChat\code( $option ) );
$option['hide'] = array( 7 );
$out['hidden']  = tag();
echo json_encode( $out, JSON_UNESCAPED_SLASHES );
