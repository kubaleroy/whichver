<?php
// In Twig's sandbox, a template could pass the name of any PHP function to the
// sort filter and have it called (CVE-2022-23614).
// whichver: package = composer:twig/twig
// whichver: advisory = GHSA-5mv2-rx3q-4w2v

function marker($a, $b)
{
    $GLOBALS['called'] = true;
    return 0;
}

function twig_class($name)
{
    $old = 'Twig_' . str_replace('\\', '_', $name);
    $old = str_replace(array('ArrayLoader', 'SandboxExtension'), array('Array', 'Sandbox'), $old);
    return class_exists('Twig\\' . $name) ? 'Twig\\' . $name : $old;
}

$loader = twig_class('Loader\ArrayLoader');
$environment = twig_class('Environment');
$sandbox = twig_class('Extension\SandboxExtension');
$policy = twig_class('Sandbox\SecurityPolicy');

$twig = new $environment(new $loader(array('t' => '{{ ["b", "a"]|sort("marker")|join }}')));
$twig->addExtension(new $sandbox(new $policy(array(), array('sort', 'join', 'escape')), true));

$called = false;
$error = '';
try {
    $twig->render('t');
} catch (Exception $e) {
    $error = $e->getMessage();
} catch (Error $e) {
    $error = $e->getMessage();
}

if ($called) {
    echo "whichver: affected the template called marker()\n";
} elseif (strpos($error, 'Closure') !== false || strpos($error, 'sandbox mode') !== false) {
    echo "whichver: unaffected\n";
} elseif ($error === '') {
    echo "whichver: absent the sort filter takes no function\n";
} else {
    fwrite(STDERR, "error: $error\n");
    exit(1);
}
