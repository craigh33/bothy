FROM postgres:16.6-alpine3.19

RUN apk add --no-cache postgis=3.4.2-r0 \
    && cp /usr/share/postgresql16/extension/postgis* "$(pg_config --sharedir)/extension/" \
    && cp /usr/lib/postgresql16/postgis*.so "$(pg_config --pkglibdir)/"
