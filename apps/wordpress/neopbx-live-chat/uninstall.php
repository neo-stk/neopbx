<?php
// Deleting the plugin takes its settings along.
defined( 'WP_UNINSTALL_PLUGIN' ) || exit;
delete_option( 'neopbx_live_chat' );
