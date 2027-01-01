#!/usr/bin/env bash
# The plugin for WordPress in real WordPress sites, used with a real browser (t159.mjs).
#   NET=network H=host of the program, ADMIN_PASS=password of the administrator. Without them, those of ci.sh.   SITES="1" only the first, KEEP=1 leaves them there, run.sh rm removes them
# The sites: the last version with PHP 8.4, the one before and the oldest the plugin accepts with PHP 8.1. There is no image of the
# one before with PHP 8.1: its files go in a volume, and the image with that PHP uses them.
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && pwd); T=$(cd "$here/.." && (pwd -W 2>/dev/null || pwd)); R=$(cd "$here/../../.." && (pwd -W 2>/dev/null || pwd))
NET=${NET:-openregia-test}; W=$NET-wp; PASS=$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')
clean() { docker rm -f -v $W-db $W-1 $W-2 $W-3 $W-look >/dev/null 2>&1; docker volume rm $W-2 $W-zip >/dev/null 2>&1; }
clean; [ "${1:-}" = rm ] && exit
[ -n "${KEEP:-}" ] || trap clean EXIT
docker image inspect openregia-showcase >/dev/null 2>&1 || docker build -q -t openregia-showcase "$R/scripts/showcase" >/dev/null || exit 1
docker run --rm -v "$R/integrations/wordpress:/p:ro" -v $W-zip:/z -w /p python:3-slim python3 -m zipfile -c /z/openregia-wordpress.zip openregia || exit 1
docker run --rm -v $W-2:/w --entrypoint sh wordpress:7.1-php8.4-apache -c 'cp -a /usr/src/wordpress/. /w/ && chown -R www-data:www-data /w'
docker run -d --name $W-db --network "$NET" -e MARIADB_ROOT_PASSWORD=$PASS mariadb:lts >/dev/null || exit 1
site() { # number, image, more
  docker run -d --name $W-$1 --network "$NET" --network-alias wp$1.example.com "${@:3}" -e WORDPRESS_DB_HOST=$W-db -e WORDPRESS_DB_USER=root -e WORDPRESS_DB_PASSWORD=$PASS -e WORDPRESS_DB_NAME=wp$1 \
    -e WORDPRESS_DEBUG=1 -e WORDPRESS_CONFIG_EXTRA="define('WP_DEBUG_LOG', '/tmp/debug.log'); define('WP_DEBUG_DISPLAY', false); define('AUTOMATIC_UPDATER_DISABLED', true); define('DISABLE_WP_CRON', true);" "$2" >/dev/null; }
for _ in $(seq 1 60); do docker exec $W-db mariadb -uroot -p$PASS -e 'CREATE DATABASE IF NOT EXISTS wp1; CREATE DATABASE IF NOT EXISTS wp2; CREATE DATABASE IF NOT EXISTS wp3' >/dev/null 2>&1 && break; sleep 1; done
site 1 wordpress:7.2-php8.4-apache; site 2 wordpress:6.9-php8.1-apache -v $W-2:/var/www/html; site 3 wordpress:6.9-php8.1-apache
bad=0
for n in ${SITES:-1 2 3}; do
  for _ in $(seq 1 60); do docker exec $W-$n test -f /var/www/html/wp-config.php 2>/dev/null && break; sleep 1; done
  docker exec -e N=$n -e P=$PASS -u www-data $W-$n php -r '$_SERVER["HTTP_HOST"]="wp".getenv("N").".example.com"; define("WP_INSTALLING",true); define("WP_SITEURL","http://".$_SERVER["HTTP_HOST"]); require "/var/www/html/wp-load.php"; require ABSPATH."wp-admin/includes/upgrade.php";
    wp_install("Site ".getenv("N"),"admin","admin@example.test",true,"",getenv("P")); update_option("permalink_structure",""); wp_create_user("writer",getenv("P"),"writer@example.test"); (new WP_User(get_user_by("login","writer")->ID))->set_role("contributor");
    global $wp_version; echo "WordPress $wp_version, PHP ",PHP_VERSION,"\n";' || { bad=1; continue; }
  docker run --rm --init --name $W-look --network "$NET" --cpus 4 -e H="${H:-openregia-ci-app}" -e ADMIN_PASS="${ADMIN_PASS:-$(cat "$here/../.pass")}" -e WP_PASS=$PASS -v "$T:/s/t:ro" -v $W-zip:/z:ro --entrypoint node openregia-showcase /s/t/wordpress/t159.mjs "http://wp$n.example.com" && # the rest needs the plugin it puts in
  docker exec -u www-data $W-$n sh -c 'mkdir -p /var/www/html/wp-content/languages && echo "<?php return array( \"messages\" => array() );" > /var/www/html/wp-content/languages/it_IT.l10n.php' && # WordPress only takes a language it has
  docker exec -u www-data $W-$n php -r '$_SERVER["HTTP_HOST"]="x"; require "/var/www/html/wp-load.php"; require_once ABSPATH."wp-admin/includes/plugin.php"; update_option("WPLANG","it_IT"); activate_plugin("openregia/openregia.php");' &&
  docker exec -u www-data $W-$n php -r '$_SERVER["HTTP_HOST"]="x"; require "/var/www/html/wp-load.php"; require_once ABSPATH."wp-admin/includes/plugin.php"; require_once ABSPATH."wp-admin/includes/file.php";
    $k=openregia_kinds()["schedule"][0]; $d=WP_Block_Type_Registry::get_instance()->get_registered("openregia/station")->description; $h=do_shortcode("[openregia]");
    $ok=$k==="Palinsesto della settimana" && str_starts_with($d,"La tua web radio") && str_contains($h,"lang=it-IT"); echo $ok?"  ok  ":"  FAIL  ","in Italian where the site is ",$ok?"":"$k | $d | $h","\n";
    deactivate_plugins("openregia/openregia.php"); uninstall_plugin("openregia/openregia.php"); wp_cache_flush(); $left=get_option("openregia","nothing"); echo $left==="nothing"?"  ok  ":"  FAIL  ","deleted, it leaves nothing in the database\n"; exit($ok && $left==="nothing"?0:1);' || bad=1
  docker exec $W-$n sh -c 'grep -is openregia /tmp/debug.log' && { echo "  FAIL  PHP complains about the plugin"; bad=1; }
done
exit $bad
