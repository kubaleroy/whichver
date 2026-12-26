<?php
// Loaded before the reproducer, on PHP 5.6 and later.
require '/work/vendor/autoload.php';
set_exception_handler(function ($e) {
    $name = explode('\\', get_class($e));
    fwrite(STDERR, $e . "\n" . end($name) . ': ' . strtok($e->getMessage(), "\n") . "\n");
    exit(255);
});
