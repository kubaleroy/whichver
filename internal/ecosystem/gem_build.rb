# Unpacks the downloaded gems and compiles their extensions. This runs package
# code, so it runs without network. Has to work on Ruby 2.1. A dependency that
# does not build is reported but does not stop anything: often it is optional.
require 'fileutils'
require 'rubygems/installer'

tested = ARGV[0]
ready = []
File.readlines('/work/files/order').each do |line|
  name, version, file = line.split
  options = { :install_dir => '/work/gems', :force => true, :ignore_dependencies => true, :document => [],
              :wrappers => true, :bin_dir => '/work/bin' }
  begin
    path = "/work/files/#{file}"
    installer = Gem::Installer.respond_to?(:at) ? Gem::Installer.at(path, options) : Gem::Installer.new(path, options)
    installer.install
    Gem::Specification.reset
    ready << "#{name} #{version}\n"
  rescue StandardError, ScriptError => e
    lines = e.message.lines.map(&:chomp)
    warn e.message
    why = lines.grep(/error:|\*\*\*|Error/).first || lines.first
    warn "error: #{name} #{version} did not build: #{why.to_s.strip}"
    exit 1 if name == tested
  end
end
File.write('/work/gems/ready', ready.join)
FileUtils.rm_rf('/work/files')
