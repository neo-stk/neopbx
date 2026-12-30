<?php
// Deleting the plugin takes its settings along, on every site of a network.
defined( 'WP_UNINSTALL_PLUGIN' ) || exit;
if ( is_multisite() ) {
	foreach ( get_sites( array( 'fields' => 'ids', 'number' => 0 ) ) as $neopbx_site ) {
		switch_to_blog( $neopbx_site );
		delete_option( 'neopbx_live_chat' );
		restore_current_blog();
	}
} else {
	delete_option( 'neopbx_live_chat' );
}
