FROM python:3.13-alpine
ARG STATUS=200
ENV ORDER_STATUS=$STATUS
COPY api.py /api.py
USER 65534
CMD ["python", "/api.py"]
