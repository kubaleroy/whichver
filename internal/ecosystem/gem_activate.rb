# Loaded before the reproducer: makes `require` find exactly the versions that
# were installed, also for gems that Ruby brings along itself.
File.readlines('/work/gems/ready').each do |line|
  name, version = line.split
  begin
    gem name, "= #{version}"
  rescue LoadError => e
    raise if name == ENV['WHICHVER_GEM']
    warn "warning: #{e.message}"
  end
end
# Says the error's name on a line of its own; Ruby puts it at the end of one.
at_exit do
  e = $!
  if e && !e.is_a?(SystemExit)
    $stderr.puts "#{e.class.name.to_s.split('::').last}: #{e.message.to_s.lines.first.to_s.strip}"
  end
end
